package wirelens

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

const reading = `@time 90061.50 2026-12-28 10:20:30
@link enp1s0 0x1003 1 1000 1000
@link enp2s0 0x1003 1 2000000 0
@link enp3s0 0x1003 0 0 0
@link mon0 0x1002 0 0 0
@ports enp2s0 enp3s0 mon0 
@mirrors {"data":[["mirror-local",["map",[["tx_bytes",9],["tx_packets",1234567]]]]],"headings":["name","statistics"]}
@captures 2 3000 1000 it's 1.pcapng
@archived 0 0 0 
@disk 4096 1000 500
@unit wirelens-capture.service
Id=wirelens-capture.service
LoadState=loaded
ActiveState=active
SubState=running
UnitFileState=enabled
ActiveEnterTimestamp=Sun 2026-12-27 20:40:00 CST
@unit wirelens-prune.timer
LoadState=loaded
ActiveState=active
NextElapseUSecRealtime=Mon 2026-12-28 10:25:00 CST
@unit wirelens-prune.service
LoadState=loaded
ActiveState=inactive
UnitFileState=static
`

func TestParse(t *testing.T) {
	s := New(nil)
	first, err := s.parse(reading)
	if err != nil {
		t.Fatal(err)
	}
	if first.Measured || first.Interfaces[1].RX != 0 {
		t.Error("the first reading has no rates")
	}
	next := strings.Replace(reading, "90061.50", "90063.50", 1)
	state, err := s.parse(strings.Replace(next, "1 2000000 0", "1 4500000 0", 1))
	if err != nil {
		t.Fatal(err)
	}
	if rx := state.Interfaces[1].RX; !state.Measured || rx != 10 { // 2.5 MB in 2 seconds
		t.Errorf("%v Mbps", rx)
	}
	var links []string
	for _, i := range state.Interfaces {
		links = append(links, i.Status)
	}
	if want := []string{"UP", "UP", "NO CABLE", "DOWN", "MISSING"}; !slices.Equal(links, want) {
		t.Errorf("links %v", links)
	}
	details := []string{"on: since 2026-12-27 20:40", "failed: 1,234,567 packets copied, down", "off: ", "on: next run 10:25"}
	for i, service := range state.Services {
		if got := service.State + ": " + service.Detail; got != details[i] {
			t.Errorf("%s is %q, want %q", service.Key, got, details[i])
		}
	}
	if state.Uptime != "1d 1h 1m" || state.Summary.Text != "Bridge problem: check enp3s0" {
		t.Errorf("up %s, %s", state.Uptime, state.Summary.Text)
	}
	if state.Captures != (Totals{2, 3000, "it's 1.pcapng", 1000}) || *state.Disk != (Disk{4096000, 2048000}) {
		t.Errorf("%+v %+v", state.Captures, *state.Disk)
	}

	state, err = New(nil).parse(strings.Replace(reading, "@mirrors", "", 1))
	if err != nil || state.Services[1].State != Failed || state.Services[2].Detail != ErrOpenVSwitch.Error() {
		t.Errorf("without Open vSwitch: %v %+v", err, state)
	}
	if _, err := New(nil).parse("motd\n"); err == nil {
		t.Error("an empty answer is not a state")
	}
}

// fake answers the commands that contain a text, and records all of them.
type fake struct {
	answers map[string]string
	fail    string
	ran     []string
}

func (f *fake) Run(_ context.Context, name string, args ...string) (string, error) {
	command := strings.Join(append([]string{name}, args...), " ")
	f.ran = append(f.ran, command)
	if f.fail != "" && strings.Contains(command, f.fail) {
		return "", &ExitError{Command: name, Code: 1, Output: "first\nlast"}
	}
	for text, answer := range f.answers {
		if strings.Contains(command, text) {
			return answer, nil
		}
	}
	return "", nil
}

func (f *fake) changed(text string) bool {
	return slices.ContainsFunc(f.ran, func(command string) bool { return strings.Contains(command, text) })
}

func TestRefusals(t *testing.T) {
	host := &fake{fail: "list Mirror"}
	if err := New(host).SetMon0(t.Context(), false); !errors.Is(err, ErrOpenVSwitch) || host.changed("disable") {
		t.Errorf("without Open vSwitch the recording goes on: %v, ran %q", err, host.ran)
	}
	host = &fake{answers: map[string]string{"addr show": "5: enp4s0 inet 192.168.1.9/24"}}
	if err := New(host).SetPort(t.Context(), true); !errors.Is(err, ErrPortInUse) || len(host.ran) != 1 {
		t.Errorf("port with an address: %v, ran %q", err, host.ran)
	}
	host = &fake{}
	if _, err := New(host).Archive(t.Context()); !errors.Is(err, ErrNoCaptures) || len(host.ran) != 1 {
		t.Errorf("nothing to archive: %v, ran %q", err, host.ran)
	}
	host = &fake{fail: "disable --now"}
	if err := New(host).SetClean(t.Context(), false); err == nil || err.Error() != "last" {
		t.Errorf("message of a failed command: %v", err)
	}
}

func TestQuote(t *testing.T) {
	for word, want := range map[string]string{
		"": "''", "a-b_c/1.pcapng": "a-b_c/1.pcapng", "a b": "'a b'", "it's": `'it'"'"'s'`, "$(x)": "'$(x)'", "a\nb": "'a\nb'", "ñ": "'ñ'",
	} {
		if got := Quote(word); got != want {
			t.Errorf("Quote(%q) = %s, want %s", word, got, want)
		}
	}
}
