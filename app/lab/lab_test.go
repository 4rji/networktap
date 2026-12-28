// Package lab compares this app with scripts/wirelens on a disposable server.
//
//	./lab/up.sh && WIRELENS_LAB=127.0.0.1:2222 go test ./lab
package lab

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/4rji/networktap/app/internal/remote"
	"github.com/4rji/networktap/app/internal/wirelens"
)

const load = `
import importlib.machinery, importlib.util, json, sys
loader = importlib.machinery.SourceFileLoader("w", "/repo/scripts/wirelens")
w = importlib.util.module_from_spec(importlib.util.spec_from_loader("w", loader))
sys.dont_write_bytecode = True
loader.exec_module(w)
`

const collect = load + `
s = w.Collector().collect()
f = s["captures"]
print(json.dumps({
    "summary": w.summary(s)[0], "bridge": s["bridge"], "disk": s["disk"].total,
    "links": [s["links"][n][0] for n, _ in w.INTERFACES],
    "services": [[k, l, *s["services"][k], w.question(k, s["services"][k][0] not in ("on", "failed"), s["services"])]
                 for k, l, _ in w.SWITCHES.values()],
    "captures": len(f), "latest": f[0][0] if f else "", "archived": len(s["archived"])}))`

// Everything that an action can change, without UUIDs or counters.
const snapshot = `
ovs-vsctl --bare --columns=name list Port | sort
ovs-vsctl --bare --columns=name list Mirror | sort
for m in $(ovs-vsctl --bare --columns=name list Mirror | sort); do
    for p in $(ovs-vsctl --bare --columns=select_src_port,output_port find Mirror name=$m); do
        ovs-vsctl get Port $p name; done | sort; done
for u in wirelens-capture.service wirelens-prune.timer wirelens-net.service; do
    systemctl show $u -p ActiveState,UnitFileState,DropInPaths,NeedDaemonReload; done
for i in mon0 enp4s0; do echo $i $(($(cat /sys/class/net/$i/flags) & 1)) $(cat /proc/sys/net/ipv6/conf/$i/disable_ipv6); done 2>&1
cat /etc/sysctl.d/99-wirelens.conf /etc/systemd/system/wirelens-net.service.d/* 2>&1
stat -c '%a' /var/lib/wirelens/archive /var/lib/wirelens/archive/* 2>&1
find /var/lib/wirelens/archive -name '*.pcapng' | wc -l`

func connect(t *testing.T) (remote.Config, *remote.Client) {
	host, port, err := net.SplitHostPort(os.Getenv("WIRELENS_LAB"))
	if err != nil {
		t.Skip("set WIRELENS_LAB to the address of the lab")
	}
	cfg := remote.Config{Host: host, User: "tap", Auth: remote.AuthPassword, Secret: "tap-login",
		KnownHosts: filepath.Join(t.TempDir(), "known_hosts")}
	cfg.Port, _ = strconv.Atoi(port)

	_, err = remote.Dial(t.Context(), cfg, "")
	unknown, ok := errors.AsType[*remote.UnknownHostError](err)
	if !ok {
		t.Fatalf("a new server must ask for confirmation, got %v", err)
	}
	c, err := remote.Dial(t.Context(), cfg, unknown.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return cfg, c
}

func run(t *testing.T, c *remote.Client, name string, args ...string) string {
	t.Helper()
	out, err := c.Run(t.Context(), name, args...)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return out
}

// Packet counts and clock times change between the two readings.
var changing = regexp.MustCompile(`\d[\d,]* packets|\d\d:\d\d`)

// A service that has just started creates its file a moment later, so two
// different readings are repeated before calling them a failure.
func compareState(t *testing.T, c *remote.Client, s *wirelens.Server) {
	t.Helper()
	var ours, python string
	for range 4 {
		if ours, python = readings(t, c, s); ours == python {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Errorf("state differs\n    go: %s\npython: %s", ours, python)
}

func readings(t *testing.T, c *remote.Client, s *wirelens.Server) (string, string) {
	t.Helper()
	state, err := s.Collect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	links, services := []any{}, []any{}
	for _, i := range state.Interfaces {
		links = append(links, i.Status)
	}
	for _, i := range state.Services {
		services = append(services, []any{i.Key, i.Label, i.State, i.Detail, i.Question})
	}
	ours, _ := json.Marshal(map[string]any{
		"summary": state.Summary.Text, "bridge": []any{state.Bridge.State, state.Bridge.Detail}, "disk": state.Disk.Total,
		"links": links, "services": services,
		"captures": state.Captures.Count, "latest": state.Captures.Latest, "archived": state.Archived.Count})
	var theirs any
	if err := json.Unmarshal([]byte(run(t, c, "python3", "-c", collect)), &theirs); err != nil {
		t.Fatal(err)
	}
	python, _ := json.Marshal(theirs)
	return changing.ReplaceAllString(string(ours), "N"), changing.ReplaceAllString(string(python), "N")
}

// Every action starts from the same state, once with each version, and has to
// leave the server equal.
func TestSameAsPython(t *testing.T) {
	_, c := connect(t)
	s := wirelens.New(c)
	python := func(code string) { t.Helper(); run(t, c, "python3", "-c", load+code) }
	allOff := "w.set_mon0(False); w.set_clean(False); w.set_port(False)"
	const allOn = "w.set_record(True); w.set_clean(True); w.set_port(False)"
	tests := []struct {
		name, start, python string
		act                 func() error
	}{
		{"record off", allOn, "w.set_record(False)", func() error { return s.SetRecord(t.Context(), false) }},
		{"record on", allOn + "; w.set_record(False)", "w.set_record(True)", func() error { return s.SetRecord(t.Context(), true) }},
		{"mon0 off while recording", allOn, "w.set_mon0(False)", func() error { return s.SetMon0(t.Context(), false) }},
		{"mon0 off twice", allOn + "; w.set_mon0(False)", "w.set_mon0(False)", func() error { return s.SetMon0(t.Context(), false) }},
		{"mon0 on", allOn + "; w.set_mon0(False)", "w.set_mon0(True)", func() error { return s.SetMon0(t.Context(), true) }},
		{"record on without mon0", allOn + "; w.set_mon0(False)", "w.set_record(True)", func() error { return s.SetRecord(t.Context(), true) }},
		{"port on", allOn, "w.set_port(True)", func() error { return s.SetPort(t.Context(), true) }},
		{"port on twice", allOn + "; w.set_port(True)", "w.set_port(True)", func() error { return s.SetPort(t.Context(), true) }},
		{"port off", allOn + "; w.set_port(True)", "w.set_port(False)", func() error { return s.SetPort(t.Context(), false) }},
		{"port off twice", allOn, "w.set_port(False)", func() error { return s.SetPort(t.Context(), false) }},
		{"clean off", allOn, "w.set_clean(False)", func() error { return s.SetClean(t.Context(), false) }},
		{"clean on", allOn + "; w.set_clean(False)", "w.set_clean(True)", func() error { return s.SetClean(t.Context(), true) }},
		{"start all", allOff, "w.start_all()", func() error { return s.StartAll(t.Context()) }},
		{"start all twice", allOff + "; w.start_all()", "w.start_all()", func() error { return s.StartAll(t.Context()) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			python(test.start)
			python(test.python)
			want := run(t, c, "sh", "-c", snapshot)
			python(test.start)
			if err := test.act(); err != nil {
				t.Fatal(err)
			}
			if got := run(t, c, "sh", "-c", snapshot); got != want {
				t.Errorf("the server differs\n--- go\n%s\n--- python\n%s", got, want)
			}
			compareState(t, c, s)
		})
	}
	python(allOn)
}

func TestArchive(t *testing.T) {
	_, c := connect(t)
	s := wirelens.New(c)
	run(t, c, "sh", "-c", `rm -rf /var/lib/wirelens/archive`)
	run(t, c, "touch", wirelens.CaptureDir+"/it's a \"test\" $(x).pcapng", wirelens.CaptureDir+"/notes.txt")
	before, err := s.Captures(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	folder, err := s.Archive(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.Captures(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range after {
		if !file.Archived || filepath.Dir(file.Path) != wirelens.ArchiveDir+"/"+folder {
			t.Errorf("not archived: %+v", file)
		}
	}
	if len(after) != len(before) || len(after) < 2 {
		t.Errorf("%d files became %d", len(before), len(after))
	}
	if left := strings.TrimSpace(run(t, c, "ls", wirelens.CaptureDir)); left != "notes.txt" {
		t.Errorf("left in captures: %q", left)
	}
	if modes := run(t, c, "stat", "-c", "%a", wirelens.ArchiveDir, wirelens.ArchiveDir+"/"+folder); modes != "700\n700\n" {
		t.Errorf("modes: %q", modes)
	}
	compareState(t, c, s)
	if _, err := s.Archive(t.Context()); !errors.Is(err, wirelens.ErrNoCaptures) {
		t.Errorf("archiving nothing: %v", err)
	}
	if err := s.SetRecord(t.Context(), true); err != nil {
		t.Error(err)
	}
	run(t, c, "rm", wirelens.CaptureDir+"/notes.txt")
}

func TestDownload(t *testing.T) {
	_, c := connect(t)
	path := "/var/tmp/it's big.bin"
	run(t, c, "sh", "-c", `head -c 40000001 /dev/urandom > "$1" && chmod 600 "$1"`, "sh", path)
	defer run(t, c, "rm", path)
	hash, last := sha256.New(), int64(0)
	if err := c.Download(t.Context(), path, hash, func(done, _ int64) { last = done }); err != nil {
		t.Fatal(err)
	}
	want, _, _ := strings.Cut(run(t, c, "sha256sum", path), " ")
	if got := hex.EncodeToString(hash.Sum(nil)); got != strings.TrimPrefix(want, "\\") || last != 40000001 {
		t.Errorf("%d bytes, sum %s, want %s", last, got, want)
	}

	ctx, cancel := context.WithCancel(t.Context())
	if err := c.Download(ctx, path, io.Discard, func(int64, int64) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	if err := c.Download(t.Context(), "/missing", io.Discard, nil); err == nil || !strings.Contains(err.Error(), "No such file") {
		t.Errorf("missing file: %v", err)
	}
	run(t, c, "true") // The shell still works
}

func TestKeys(t *testing.T) {
	cfg, c := connect(t)
	run(t, c, "sh", "-c", `echo 'tap ALL=(ALL) NOPASSWD: ALL' > /etc/sudoers.d/lab`)
	defer run(t, c, "rm", "-rf", "/etc/sudoers.d/lab", "/home/tap/.ssh")

	dir := t.TempDir()
	authorized := ""
	newKey := func(name, passphrase string) string {
		file := filepath.Join(dir, name)
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", passphrase, "-f", file).CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
		public, _ := os.ReadFile(file + ".pub")
		authorized += string(public)
		return file
	}
	plain, locked := newKey("plain", ""), newKey("locked", "open sesame")
	run(t, c, "sh", "-c", `mkdir -p /home/tap/.ssh && printf %s "$1" > /home/tap/.ssh/authorized_keys && chown -R tap: /home/tap/.ssh`, "sh", authorized)
	stranger := newKey("stranger", "")

	key := cfg
	key.Auth, key.Secret = remote.AuthKey, ""
	try := func(file, passphrase, problem string) {
		t.Helper()
		key.KeyFile, key.Secret = file, passphrase
		c, err := remote.Dial(t.Context(), key, "")
		if err == nil {
			run(t, c, "true")
			c.Close()
		}
		if problem == "" && err != nil || problem != "" && (err == nil || !strings.Contains(err.Error(), problem)) {
			t.Errorf("%s with %q: %v, expected %q", filepath.Base(file), passphrase, err, problem)
		}
	}
	try(plain, "", "")
	try(locked, "open sesame", "")
	try(locked, "", "has a passphrase")
	try(locked, "wrong", "wrong passphrase")
	try(stranger, "", "rejected the user tap (keys tried: 1)")
	try(filepath.Join(dir, "none"), "", "no such file")

	// The agent has the locked key, so its passphrase is not needed
	private, _ := os.ReadFile(locked)
	raw, err := ssh.ParseRawPrivateKeyWithPassphrase(private, []byte("open sesame"))
	if err != nil {
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: raw}); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "agent")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(keyring, conn)
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", socket)
	try(locked, "", "")
	auto := cfg
	auto.Auth, auto.Secret = remote.AuthAuto, ""
	if c, err := remote.Dial(t.Context(), auto, ""); err != nil {
		t.Errorf("agent: %v", err)
	} else {
		c.Close()
	}

	// Another key in known_hosts for this address
	public, _ := os.ReadFile(stranger + ".pub")
	name := knownhosts.Normalize(net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)))
	if err := os.WriteFile(cfg.KnownHosts, []byte(name+" "+string(public)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = remote.Dial(t.Context(), cfg, "")
	changed, ok := errors.AsType[*remote.HostChangedError](err)
	if !ok {
		t.Fatalf("changed host key: %v", err)
	}
	if _, err = remote.Dial(t.Context(), cfg, changed.Fingerprint); err == nil {
		t.Error("a changed host key must never be accepted")
	}
}

func TestShell(t *testing.T) {
	cfg, c := connect(t)
	for _, text := range []string{"", "a", "a\n", "a\n\n", "it's $HOME `id` \\ \"x\"\nñ"} {
		if got := run(t, c, "printf", "%s", text); got != text {
			t.Errorf("sent %q, received %q", text, got)
		}
	}
	if got := run(t, c, "id", "-u"); got != "0\n" {
		t.Errorf("uid %q", got)
	}
	_, err := c.Run(t.Context(), "sh", "-c", "echo out; echo first >&2; echo last >&2; exit 3")
	if exit, ok := errors.AsType[*wirelens.ExitError](err); !ok || exit.Code != 3 || exit.Error() != "last" {
		t.Errorf("failed command: %#v", err)
	}
	if big := run(t, c, "head", "-c", "5000000", "/dev/zero"); len(big) != 5000000 {
		t.Errorf("%d bytes", len(big))
	}

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := c.Run(ctx, "sleep", "20"); !errors.Is(err, remote.ErrDisconnected) {
		t.Errorf("cancelled command: %v", err)
	}
	if _, err := c.Run(t.Context(), "true"); !errors.Is(err, remote.ErrDisconnected) {
		t.Errorf("after closing: %v", err)
	}

	cfg.SudoPassword = "wrong"
	_, err = remote.Dial(t.Context(), cfg, "")
	if sudo, ok := errors.AsType[*remote.SudoError](err); !ok || !sudo.Wrong {
		t.Errorf("wrong sudo password: %v", err)
	}
	cfg.User, cfg.Secret, cfg.SudoPassword = "nosudo", "nosudo-login", ""
	if _, err = remote.Dial(t.Context(), cfg, ""); err == nil || !strings.Contains(err.Error(), "sudoers") {
		t.Errorf("user without sudo: %v", err)
	}
	cfg.User, cfg.Secret = "tap", "wrong"
	_, err = remote.Dial(t.Context(), cfg, "")
	if _, ok := errors.AsType[*remote.LoginError](err); !ok {
		t.Errorf("wrong password: %v", err)
	}
}
