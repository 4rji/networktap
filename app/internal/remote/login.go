package remote

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Ways to log in
const (
	AuthAuto     = "auto"     // The SSH agent and the keys of ~/.ssh/config
	AuthKey      = "key"      // Only KeyFile. Secret is its passphrase
	AuthPassword = "password" // Secret is the password
)

// Config says where to connect. Host can be an alias of ~/.ssh/config, and
// what is left empty is taken from there.
type Config struct {
	Host         string
	Port         int
	User         string
	Auth         string
	KeyFile      string
	Secret       string
	SudoPassword string // Defaults to Secret with AuthPassword
	KnownHosts   string // Defaults to the files that ssh uses
}

// UnknownHostError is a server that is not in known_hosts.
type UnknownHostError struct {
	Host        string `json:"host"`
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

func (e *UnknownHostError) Error() string {
	return fmt.Sprintf("%s is not in known_hosts (%s %s)", e.Host, e.Type, e.Fingerprint)
}

// HostChangedError is a server whose key is not the one in known_hosts.
type HostChangedError struct{ Host, Fingerprint, File string }

func (e *HostChangedError) Error() string {
	return fmt.Sprintf("The key of %s changed (now %s). It may be another computer. "+
		"If you reinstalled the server, delete the old key: ssh-keygen -R '%s' -f %s", e.Host, e.Fingerprint, e.Host, e.File)
}

// LoginError means that the server rejected the user.
type LoginError struct{ message string }

func (e *LoginError) Error() string { return e.message }

type target struct {
	host, port, user, alias string
	identities, knownHosts  []string
	agent                   string
	onlyIdentities          bool
}

func (t *target) address() string { return net.JoinHostPort(t.host, t.port) }

// knownName is the address to look for in known_hosts.
func (t *target) knownName() string {
	if t.alias != "" {
		return net.JoinHostPort(t.alias, "22")
	}
	return t.address()
}

func expand(path string) string {
	if rest, found := strings.CutPrefix(path, "~/"); found {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return path
}

// resolve asks ssh -G, so aliases, Include and Match work as in the terminal.
func resolve(ctx context.Context, cfg Config) (*target, error) {
	if cfg.Host == "" {
		return nil, errors.New("Write the address of the server")
	}
	t := &target{host: cfg.Host, port: "22", user: cfg.User, agent: os.Getenv("SSH_AUTH_SOCK"),
		knownHosts: []string{expand("~/.ssh/known_hosts")}}
	args := []string{"-G"}
	if cfg.User != "" {
		args = append(args, "-l", cfg.User)
	}
	if cfg.Port != 0 {
		t.port = strconv.Itoa(cfg.Port)
		args = append(args, "-p", t.port)
	}
	out, err := exec.CommandContext(ctx, "ssh", append(args, "--", cfg.Host)...).Output()
	if errors.Is(err, exec.ErrNotFound) {
		if t.user == "" {
			if me, err := user.Current(); err == nil {
				t.user = me.Username
			}
		}
		return t, nil
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("ssh cannot read the configuration of this host: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, err
	}
	var global []string
	for line := range strings.Lines(string(out)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch key {
		case "hostname":
			t.host = value
		case "port":
			t.port = value
		case "user":
			t.user = value
		case "hostkeyalias":
			t.alias = value
		case "identityfile":
			t.identities = append(t.identities, expand(value))
		case "identitiesonly":
			t.onlyIdentities = value == "yes"
		case "identityagent":
			if value == "none" {
				t.agent = ""
			} else if value != "SSH_AUTH_SOCK" {
				t.agent = expand(os.ExpandEnv(strings.Trim(value, `"`)))
			}
		case "userknownhostsfile":
			t.knownHosts = nil
			for _, file := range strings.Fields(value) {
				t.knownHosts = append(t.knownHosts, expand(file))
			}
		case "globalknownhostsfile":
			global = strings.Fields(value)
		case "proxyjump", "proxycommand":
			if value != "none" {
				return nil, fmt.Errorf("%s uses %s in ~/.ssh/config, which WireLens does not support yet", cfg.Host, key)
			}
		}
	}
	t.knownHosts = append(t.knownHosts, global...) // New keys go to the first file
	if cfg.KnownHosts != "" {
		t.knownHosts = []string{cfg.KnownHosts}
	}
	return t, nil
}

type login struct {
	methods []ssh.AuthMethod
	notes   []string // Why a key was not used
	keys    int
	agent   net.Conn
}

func (l *login) close() {
	if l.agent != nil {
		l.agent.Close()
	}
}

func (t *target) login(cfg Config) (*login, error) {
	l := &login{}
	if cfg.Auth == AuthPassword {
		l.methods = []ssh.AuthMethod{ssh.Password(cfg.Secret),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				return slices.Repeat([]string{cfg.Secret}, len(questions)), nil
			})}
		return l, nil
	}

	files, only := t.identities, t.onlyIdentities
	if cfg.Auth == AuthKey {
		if cfg.KeyFile == "" {
			return nil, errors.New("Choose a key file")
		}
		files, only = []string{expand(cfg.KeyFile)}, true
	}
	var fromAgent []ssh.Signer
	if t.agent != "" {
		if conn, err := net.Dial("unix", t.agent); err == nil {
			l.agent = conn
			fromAgent, _ = agent.NewClient(conn).Signers()
		}
	}

	// The keys of the configuration go first: the server closes the
	// connection after a few keys that it does not know.
	var signers []ssh.Signer
	for _, file := range files {
		signer, err := loadKey(file, cfg.Secret, fromAgent)
		switch {
		case err == nil:
			signers = append(signers, signer)
			fromAgent = slices.DeleteFunc(fromAgent, func(s ssh.Signer) bool { return sameKey(s.PublicKey(), signer.PublicKey()) })
		case cfg.Auth == AuthKey:
			l.close()
			return nil, err
		case !errors.Is(err, os.ErrNotExist):
			l.notes = append(l.notes, err.Error())
		}
	}
	if !only {
		signers = append(signers, fromAgent...)
	}
	l.keys = len(signers)
	l.methods = []ssh.AuthMethod{ssh.PublicKeys(signers...)}
	return l, nil
}

func sameKey(a, b ssh.PublicKey) bool { return bytes.Equal(a.Marshal(), b.Marshal()) }

// loadKey prefers the copy in the agent, which does not need the passphrase.
func loadKey(file, passphrase string, fromAgent []ssh.Signer) (ssh.Signer, error) {
	if data, err := os.ReadFile(file + ".pub"); err == nil {
		if public, _, _, _, err := ssh.ParseAuthorizedKey(data); err == nil {
			for _, signer := range fromAgent {
				if sameKey(signer.PublicKey(), public) {
					return signer, nil
				}
			}
		}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(data)
	var locked *ssh.PassphraseMissingError
	if !errors.As(err, &locked) {
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		return signer, nil
	}
	if passphrase == "" {
		return nil, fmt.Errorf("%s has a passphrase: choose it as key file and write the passphrase", file)
	}
	if signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase)); err != nil {
		return nil, fmt.Errorf("%s: wrong passphrase", file)
	}
	return signer, nil
}

func loginError(err error, t *target, l *login) error {
	if unknown, ok := errors.AsType[*UnknownHostError](err); ok {
		return unknown
	}
	if changed, ok := errors.AsType[*HostChangedError](err); ok {
		return changed
	}
	if !strings.Contains(err.Error(), "unable to authenticate") {
		return err
	}
	message := fmt.Sprintf("%s rejected the user %s", t.host, t.user)
	if len(l.methods) == 1 { // Keys
		message += fmt.Sprintf(" (keys tried: %d)", l.keys)
	}
	return &LoginError{strings.Join(append([]string{message}, l.notes...), ". ")}
}

// anyKey is not a key. Looking for it returns the keys that a host does have.
type anyKey struct{}

func (anyKey) Type() string                        { return "any" }
func (anyKey) Marshal() []byte                     { return []byte("any") }
func (anyKey) Verify([]byte, *ssh.Signature) error { return errors.New("not a key") }

func (t *target) hostKeys(trust string) (ssh.HostKeyCallback, []string, error) {
	files := slices.DeleteFunc(slices.Clone(t.knownHosts), func(file string) bool {
		_, err := os.Stat(file)
		return err != nil
	})
	known, err := knownhosts.New(files...)
	if err != nil {
		return nil, nil, err
	}

	// Ask first for the types that are already known. Otherwise a server with
	// several keys can send another one, which looks like a changed key.
	var found *knownhosts.KeyError
	errors.As(known(t.knownName(), &net.TCPAddr{IP: net.IPv4zero}, anyKey{}), &found)
	rank := func(algorithm string) int {
		if found != nil {
			for _, want := range found.Want {
				if algorithm == want.Key.Type() || want.Key.Type() == ssh.KeyAlgoRSA && strings.HasPrefix(algorithm, "rsa-") {
					return 0
				}
			}
		}
		if algorithm == ssh.KeyAlgoED25519 { // The first choice of ssh too
			return 1
		}
		return 2
	}
	algorithms := ssh.SupportedAlgorithms().HostKeys
	slices.SortStableFunc(algorithms, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })

	return func(address string, remote net.Addr, key ssh.PublicKey) error {
		err := known(address, remote, key)
		var bad *knownhosts.KeyError
		if !errors.As(err, &bad) {
			return err
		}
		name, fingerprint := knownhosts.Normalize(address), ssh.FingerprintSHA256(key)
		if len(bad.Want) > 0 {
			return &HostChangedError{name, fingerprint, bad.Want[0].Filename}
		}
		if trust != fingerprint {
			return &UnknownHostError{name, key.Type(), fingerprint}
		}
		return remember(t.knownHosts[0], name, key)
	}, algorithms, nil
}

func remember(file, name string, key ssh.PublicKey) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	line := knownhosts.Line([]string{name}, key) + "\n"
	if old, err := os.ReadFile(file); err == nil && len(old) > 0 && old[len(old)-1] != '\n' {
		line = "\n" + line
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line)
	return errors.Join(err, f.Close())
}
