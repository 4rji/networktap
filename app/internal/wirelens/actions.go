package wirelens

import (
	"context"
	"fmt"
	"path"
	"strings"
)

func (s *Server) mirrorOn(ctx context.Context, name, port string, setup ...string) error {
	found, err := s.mirrors(ctx)
	if err != nil {
		return err
	}
	if _, exists := found[name]; exists {
		return nil
	}
	args := append([]string{"--", "--may-exist", "add-port", bridge, port}, setup...)
	return s.ovs(ctx, append(args,
		"--", "--id=@p2", "get", "Port", endpoint,
		"--", "--id=@p3", "get", "Port", uplink,
		"--", "--id=@out", "get", "Port", port,
		"--", "--id=@m", "create", "Mirror", "name="+name,
		"select-src-port=@p2,@p3", "output-port=@out",
		"--", "add", "Bridge", bridge, "mirrors", "@m")...)
}

// SetRecord turns the recording to disk on or off. It needs the mon0 copy.
func (s *Server) SetRecord(ctx context.Context, on bool) error {
	if on {
		if err := s.SetMon0(ctx, true); err != nil {
			return err
		}
		return s.run(ctx, "systemctl", "enable", "--now", captureUnit)
	}
	if err := s.run(ctx, "systemctl", "disable", "--now", captureUnit); err != nil {
		return err
	}
	return s.try(ctx, "systemctl", "reset-failed", captureUnit)
}

// SetMon0 turns the local copy on or off. Turning it off also stops the recording.
func (s *Server) SetMon0(ctx context.Context, on bool) error {
	if on {
		err := s.mirrorOn(ctx, "mirror-local", monitor, "--", "set", "Interface", monitor, "type=internal")
		if err != nil {
			return err
		}
		return s.run(ctx, "ip", "link", "set", monitor, "up")
	}
	found, err := s.mirrors(ctx) // Checked first, so a failure does not stop the recording
	if err != nil {
		return err
	}
	recording, err := s.running(ctx, captureUnit)
	if err != nil {
		return err
	}
	if recording {
		if err := s.SetRecord(ctx, false); err != nil {
			return err
		}
	}
	if _, exists := found["mirror-local"]; !exists {
		return nil
	}
	return s.ovs(ctx, "--", "--id=@m", "get", "Mirror", "mirror-local",
		"--", "remove", "Bridge", bridge, "mirrors", "@m")
}

// SetPort turns the copy to the physical analyzer port on or off.
func (s *Server) SetPort(ctx context.Context, on bool) error {
	if on {
		return s.portOn(ctx)
	}
	found, err := s.mirrors(ctx)
	if err != nil {
		return err
	}
	// Mirror and port go in one transaction: enp4s0 must never become a normal bridge port.
	var remove []string
	if _, exists := found["mirror-external"]; exists {
		remove = []string{"--", "--id=@m", "get", "Mirror", "mirror-external",
			"--", "remove", "Bridge", bridge, "mirrors", "@m"}
	}
	if err := s.ovs(ctx, append(remove, "--", "--if-exists", "del-port", bridge, external)...); err != nil {
		return err
	}
	if err := s.run(ctx, "ip", "link", "set", external, "down"); err != nil {
		return err
	}
	if err := s.run(ctx, "rm", "-f", dropIn); err != nil {
		return err
	}
	return s.run(ctx, "systemctl", "daemon-reload")
}

func (s *Server) portOn(ctx context.Context) error {
	address, err := s.host.Run(ctx, "ip", "-4", "-o", "addr", "show", "dev", external, "scope", "global")
	if err != nil {
		return err
	}
	if strings.TrimSpace(address) != "" {
		return ErrPortInUse
	}
	key := "net.ipv6.conf." + external + ".disable_ipv6"
	err = s.run(ctx, "sh", "-c", `grep -qxF "$1" "$2" 2>/dev/null || echo "$1" >> "$2"`, "sh", key+" = 1", sysctlFile)
	if err != nil {
		return err
	}
	if err := s.run(ctx, "sysctl", "-w", key+"=1"); err != nil {
		return err
	}
	if err := s.mirrorOn(ctx, "mirror-external", external); err != nil {
		return err
	}
	if err := s.run(ctx, "ip", "link", "set", external, "up"); err != nil {
		return err
	}
	err = s.run(ctx, "sh", "-c", `mkdir -p "$(dirname "$2")" && printf %s "$1" > "$2"`, "sh",
		"[Service]\nExecStart=-ip link set "+external+" up\n", dropIn)
	if err != nil {
		return err
	}
	return s.run(ctx, "systemctl", "daemon-reload")
}

// SetClean turns the automatic cleanup on or off.
func (s *Server) SetClean(ctx context.Context, on bool) error {
	if on {
		return s.run(ctx, "systemctl", "enable", "--now", pruneTimer)
	}
	if err := s.run(ctx, "systemctl", "disable", "--now", pruneTimer); err != nil {
		return err
	}
	return s.try(ctx, "systemctl", "reset-failed", pruneUnit)
}

// Set turns one of the services of State on or off.
func (s *Server) Set(ctx context.Context, key string, on bool) error {
	switch key {
	case "record":
		return s.SetRecord(ctx, on)
	case "mon0":
		return s.SetMon0(ctx, on)
	case "port":
		return s.SetPort(ctx, on)
	case "clean":
		return s.SetClean(ctx, on)
	}
	return fmt.Errorf("unknown service %q", key)
}

// StartAll turns on the recording, both copies and the cleanup.
func (s *Server) StartAll(ctx context.Context) error {
	if err := s.SetRecord(ctx, true); err != nil { // Also turns on mon0
		return err
	}
	if err := s.SetClean(ctx, true); err != nil {
		return err
	}
	return s.SetPort(ctx, true) // Last, because it is refused if the port is in use
}

// The files are renamed one by one, because the cleanup can delete one
// meanwhile. mv would copy 150 GB between file systems, so that is refused.
const archiveScript = `
src=$1 base=$2
mkdir -p -m 700 "$base" || exit 1
[ "$(stat -c %d "$src")" = "$(stat -c %d "$base")" ] || { echo "$src and $base are on different file systems" >&2; exit 1; }
dst=$base/$(date +%F_%H%M%S)
mkdir -m 700 "$dst" || exit 1
for f in "$src"/*.pcapng "$src"/*.pcap; do
    [ -e "$f" ] || continue
    mv -- "$f" "$dst/" || [ ! -e "$f" ] || exit 1
done
echo "$dst"`

// Archive stops the recording and the mon0 copy, then moves every capture to
// a dated folder. It returns the name of the folder.
func (s *Server) Archive(ctx context.Context) (string, error) {
	files, err := s.captures(ctx, CaptureDir, 1)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", ErrNoCaptures
	}
	if err := s.SetMon0(ctx, false); err != nil { // Also stops the recording
		return "", err
	}
	out, err := s.host.Run(ctx, "sh", "-c", archiveScript, "sh", CaptureDir, ArchiveDir)
	if err != nil {
		return "", err
	}
	return path.Base(strings.TrimSpace(out)), nil
}
