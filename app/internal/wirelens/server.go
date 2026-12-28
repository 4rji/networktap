// Package wirelens reads and controls a WireLens server.
//
// It is the Go version of scripts/wirelens, without any interface. Every
// command goes through a Host, so the same code works locally or over SSH.
package wirelens

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	bridge   = "br-tap"
	endpoint = "enp2s0"
	uplink   = "enp3s0"
	monitor  = "mon0"
	external = "enp4s0"

	CaptureDir   = "/var/lib/wirelens/captures"
	ArchiveDir   = "/var/lib/wirelens/archive" // Never touched by the cleanup
	captureLimit = 150_000_000_000             // Same limit as wirelens-prune

	captureUnit = "wirelens-capture.service"
	pruneTimer  = "wirelens-prune.timer"
	pruneUnit   = "wirelens-prune.service"
	sysctlFile  = "/etc/sysctl.d/99-wirelens.conf"
	dropIn      = "/etc/systemd/system/wirelens-net.service.d/external-mirror.conf"
)

var interfaces = []struct{ name, role string }{
	{"enp1s0", "SSH"}, {endpoint, "Endpoint"}, {uplink, "Router"}, {monitor, "Copy"}, {external, "Analyzer"},
}

// Host runs one command as root, without a shell, and returns its stdout.
// A command that fails returns an *ExitError. Any other error means that the
// host could not be reached.
type Host interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

// ExitError is a command that ran and failed.
type ExitError struct {
	Command string
	Code    int
	Output  string // stderr, or stdout if stderr is empty
}

func (e *ExitError) Error() string {
	if e.Code == 124 {
		return e.Command + ": timed out"
	}
	lines := strings.Split(strings.TrimSpace(e.Output), "\n")
	if last := lines[len(lines)-1]; last != "" {
		return last
	}
	return fmt.Sprintf("%s failed (%d)", e.Command, e.Code)
}

var (
	ErrOpenVSwitch = errors.New("Open vSwitch is not responding")
	ErrPortInUse   = errors.New(external + " has an IP address, so it is already in use")
	ErrNoCaptures  = errors.New("There are no captures to archive")
)

// Server is one WireLens server. It is not safe for concurrent use.
type Server struct {
	host     Host
	previous map[string]counters
}

func New(host Host) *Server {
	return &Server{host: host, previous: map[string]counters{}}
}

func (s *Server) run(ctx context.Context, name string, args ...string) error {
	_, err := s.host.Run(ctx, name, args...)
	return err
}

// try runs a command whose failure does not matter. Losing the host still does.
func (s *Server) try(ctx context.Context, name string, args ...string) error {
	err := s.run(ctx, name, args...)
	if _, failed := errors.AsType[*ExitError](err); failed {
		return nil
	}
	return err
}

// ovs runs one ovs-vsctl transaction: all of it is applied, or none.
func (s *Server) ovs(ctx context.Context, args ...string) error {
	return s.run(ctx, "ovs-vsctl", append([]string{"--timeout=10"}, args...)...)
}

// mirrors returns the packets copied by each mirror.
func (s *Server) mirrors(ctx context.Context) (map[string]int64, error) {
	out, err := s.host.Run(ctx, "ovs-vsctl", "--timeout=5", "--format=json", "--columns=name,statistics", "list", "Mirror")
	if _, failed := errors.AsType[*ExitError](err); failed {
		return nil, ErrOpenVSwitch
	}
	if err != nil {
		return nil, err
	}
	return parseMirrors(out)
}

// parseMirrors reads {"headings":["name","statistics"],"data":[["mirror-local",["map",[["tx_packets",5]]]]]}.
func parseMirrors(text string) (map[string]int64, error) {
	found := map[string]int64{}
	if strings.TrimSpace(text) == "" {
		return found, nil
	}
	var table struct{ Data [][2]json.RawMessage }
	if json.Unmarshal([]byte(text), &table) != nil {
		return nil, ErrOpenVSwitch
	}
	for _, row := range table.Data {
		var name string
		var statistics [2]json.RawMessage
		var pairs [][2]json.RawMessage
		if json.Unmarshal(row[0], &name) != nil || json.Unmarshal(row[1], &statistics) != nil ||
			json.Unmarshal(statistics[1], &pairs) != nil {
			return nil, ErrOpenVSwitch
		}
		found[name] = 0
		for _, pair := range pairs {
			var packets int64
			if string(pair[0]) == `"tx_packets"` && json.Unmarshal(pair[1], &packets) == nil {
				found[name] = packets
			}
		}
	}
	return found, nil
}

const unitProperties = "Id,LoadState,ActiveState,SubState,UnitFileState,ActiveEnterTimestamp,NextElapseUSecRealtime"

// Service states
const (
	On      = "on"
	Off     = "off"
	Failed  = "failed"
	Stopped = "stopped"
	Missing = "missing"
)

func properties(text string) map[string]string {
	info := map[string]string{}
	for line := range strings.Lines(text) {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			info[key] = value
		}
	}
	return info
}

func unitState(info map[string]string) string {
	switch active := info["ActiveState"]; {
	case info["LoadState"] != "loaded":
		return Missing
	case active == "failed" || info["SubState"] == "auto-restart":
		return Failed
	case active == "active" || active == "activating" || active == "reloading":
		return On
	case info["UnitFileState"] == "enabled":
		return Stopped
	}
	return Off
}

// running reports whether a unit has something to turn off.
func (s *Server) running(ctx context.Context, unit string) (bool, error) {
	out, err := s.host.Run(ctx, "systemctl", "show", unit, "-p", unitProperties)
	if err != nil {
		return false, err
	}
	state := unitState(properties(out))
	return state != Off && state != Missing, nil
}
