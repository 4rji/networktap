// Package remote runs commands as root on a server over SSH.
//
// A Client keeps one root shell open, so sudo authenticates once per
// connection instead of once per command.
package remote

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/4rji/networktap/app/internal/wirelens"
)

const (
	dialTimeout  = 10 * time.Second
	loginTimeout = 25 * time.Second
	keepalive    = 10 * time.Second
	patience     = 30 * time.Second // On a slow link the answer waits behind a download
	sudoPrompt   = "[wirelens-sudo-password]"
	readyLine    = "[wirelens-ready]\n"
)

// ErrDisconnected means that the connection is gone. Dial again to continue.
var ErrDisconnected = errors.New("the connection to the server was lost")

// SudoError means that the server needs a sudo password.
type SudoError struct{ Wrong bool }

func (e *SudoError) Error() string {
	if e.Wrong {
		return "Wrong sudo password"
	}
	return "This user needs a password for sudo"
}

// Client implements wirelens.Host.
type Client struct {
	conn         *ssh.Client
	sudoPassword string
	mark         string // Ends the output of every command

	mu    sync.Mutex
	shell *session
}

// Dial connects, logs in and opens the root shell. For a server that is not in
// known_hosts it returns an *UnknownHostError. Calling it again with that
// fingerprint in trust saves the key and connects.
func Dial(ctx context.Context, cfg Config, trust string) (*Client, error) {
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	t, err := resolve(ctx, cfg)
	if err != nil {
		return nil, err
	}
	login, err := t.login(cfg)
	if err != nil {
		return nil, err
	}
	defer login.close()
	callback, algorithms, err := t.hostKeys(trust)
	if err != nil {
		return nil, err
	}

	tcp, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, "tcp", t.address())
	if err != nil {
		return nil, dialError(err)
	}
	stop := context.AfterFunc(ctx, func() { tcp.Close() })
	defer stop()
	conn, channels, requests, err := ssh.NewClientConn(tcp, t.knownName(), &ssh.ClientConfig{
		User: t.user, Auth: login.methods, HostKeyCallback: callback, HostKeyAlgorithms: algorithms,
	})
	if err != nil {
		tcp.Close()
		if ctx.Err() != nil {
			return nil, errors.New("the server took too long to answer")
		}
		return nil, loginError(err, t, login)
	}

	c := &Client{conn: ssh.NewClient(conn, channels, requests), sudoPassword: cfg.SudoPassword, mark: "wirelens-" + rand.Text()}
	if c.sudoPassword == "" && cfg.Auth == AuthPassword {
		c.sudoPassword = cfg.Secret
	}
	if c.shell, err = c.root("exec sh"); err != nil {
		c.Close()
		if ctx.Err() != nil {
			return nil, errors.New("sudo took too long to answer")
		}
		return nil, err
	}
	go c.keepAlive()
	return c, nil
}

// macOS blocks apps from the local network until the user allows them, and
// reports it as an unreachable host.
func dialError(err error) error {
	if errors.Is(err, syscall.EHOSTUNREACH) {
		return fmt.Errorf("%w. On a Mac, check System Settings > Privacy & Security > Local Network", err)
	}
	return err
}

// Close ends the connection. Commands that are running return ErrDisconnected.
func (c *Client) Close() { c.conn.Close() }

// keepAlive notices a server that disappeared, for example after the laptop slept.
func (c *Client) keepAlive() {
	for {
		time.Sleep(keepalive)
		timer := time.AfterFunc(patience, c.Close)
		_, _, err := c.conn.SendRequest("keepalive@openssh.com", true, nil)
		timer.Stop()
		if err != nil {
			c.Close()
			return
		}
	}
}

// Run runs one command in the root shell. Commands run one at a time.
func (c *Client) Run(ctx context.Context, name string, args ...string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A half-read answer would be mixed with the next one, so giving up
	// closes the connection.
	stop := context.AfterFunc(ctx, c.Close)
	defer stop()

	words := []string{"timeout", "30", wirelens.Quote(name)}
	for _, arg := range args {
		words = append(words, wirelens.Quote(arg))
	}
	_, err := fmt.Fprintf(c.shell.stdin, "%s </dev/null; code=$?; printf '\\n%s %%d\\n' $code; printf '\\n%[2]s %%d\\n' $code >&2\n",
		strings.Join(words, " "), c.mark)
	if err != nil {
		return "", c.lost(err)
	}
	stdout, code, err := c.answer(c.shell.stdout)
	if err != nil {
		return "", c.lost(err)
	}
	stderr, _, err := c.answer(c.shell.stderr)
	if err != nil {
		return "", c.lost(err)
	}
	if code != 0 {
		if strings.TrimSpace(stderr) == "" {
			stderr = stdout
		}
		return "", &wirelens.ExitError{Command: name, Code: code, Output: stderr}
	}
	return stdout, nil
}

func (c *Client) lost(err error) error {
	c.Close()
	return fmt.Errorf("%w (%v)", ErrDisconnected, err)
}

// answer reads until the line with the mark and the exit code.
func (c *Client) answer(r *bufio.Reader) (string, int, error) {
	var out strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return "", 0, err
		}
		if code, found := strings.CutPrefix(line, c.mark+" "); found {
			n, err := strconv.Atoi(strings.TrimSpace(code))
			return strings.TrimSuffix(out.String(), "\n"), n, err
		}
		out.WriteString(line)
	}
}

// Download copies a file of the server to w. progress receives the bytes
// copied so far and the total.
func (c *Client) Download(ctx context.Context, path string, w io.Writer, progress func(done, total int64)) error {
	s, err := c.root(fmt.Sprintf(`f=%s; size=$(stat -c %%s -- "$f") && echo "$size" && exec head -c "$size" -- "$f"`, wirelens.Quote(path)))
	if err != nil {
		return err
	}
	defer s.Close()
	stop := context.AfterFunc(ctx, func() { s.Close() })
	defer stop()

	line, err := s.stdout.ReadString('\n')
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		message, _ := io.ReadAll(io.LimitReader(s.stderr, 4096))
		return errors.New(cmp.Or(strings.TrimSpace(string(message)), ErrDisconnected.Error()))
	}
	total, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
	if err != nil {
		return err
	}
	done, err := io.Copy(w, &meter{r: s.stdout, report: func(done int64) { progress(done, total) }})
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return err
	case done != total:
		return fmt.Errorf("only %d of %d bytes arrived", done, total)
	}
	return nil
}

type meter struct {
	r      io.Reader
	done   int64
	report func(int64)
}

func (m *meter) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	m.done += int64(n)
	m.report(m.done)
	return n, err
}

type session struct {
	*ssh.Session
	stdin          io.Writer
	stdout, stderr *bufio.Reader
}

// root starts a script as root. The password is sent only after sudo asks for
// it: when it does not ask, the shell would run the password as a command.
func (c *Client) root(script string) (*session, error) {
	raw, err := c.conn.NewSession()
	if err != nil {
		return nil, err
	}
	stdin, err1 := raw.StdinPipe()
	stdout, err2 := raw.StdoutPipe()
	stderr, err3 := raw.StderrPipe()
	if err := errors.Join(err1, err2, err3); err != nil {
		raw.Close()
		return nil, err
	}
	s := &session{raw, stdin, bufio.NewReaderSize(stdout, 64<<10), bufio.NewReader(stderr)}

	ready := strings.TrimSpace(readyLine)
	inner := wirelens.Quote("export LC_ALL=C PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin; " +
		"echo '" + ready + "'; echo '" + ready + "' >&2; " + script)
	command := `if [ "$(id -u)" = 0 ]; then exec sh -c ` + inner +
		`; else exec sudo -S -p '` + sudoPrompt + `' sh -c ` + inner + `; fi`
	if err := raw.Start("exec sh -c " + wirelens.Quote(command)); err != nil {
		raw.Close()
		return nil, err
	}
	if err := s.becomeRoot(c.sudoPassword); err != nil {
		raw.Close()
		return nil, err
	}
	return s, nil
}

func (s *session) becomeRoot(password string) error {
	var seen []byte
	asked := false
	for !bytes.HasSuffix(seen, []byte(readyLine)) {
		b, err := s.stderr.ReadByte()
		if err != nil {
			return errors.New(cmp.Or(strings.TrimSpace(string(seen)), "the server did not open a root shell"))
		}
		seen = append(seen, b)
		if bytes.HasSuffix(seen, []byte(sudoPrompt)) {
			if asked || password == "" {
				return &SudoError{Wrong: asked}
			}
			asked, seen = true, nil
			if _, err := io.WriteString(s.stdin, password+"\n"); err != nil {
				return err
			}
		}
	}
	for { // Skip what the login shell printed before
		line, err := s.stdout.ReadString('\n')
		if err != nil {
			return err
		}
		if strings.HasSuffix(line, readyLine) {
			return nil
		}
	}
}
