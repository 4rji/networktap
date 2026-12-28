package wirelens

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// Levels of a status, for the interface to color.
const (
	Good    = "good"
	Warning = "warning"
	Bad     = "bad"
)

type Summary struct {
	Text  string `json:"text"`
	Level string `json:"level"`
}

type Link struct {
	Name   string  `json:"name"`
	Role   string  `json:"role"`
	Status string  `json:"status"`
	Level  string  `json:"level"`
	RX     float64 `json:"rx"` // Mbps
	TX     float64 `json:"tx"`
}

type Service struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	State    string `json:"state"`
	Detail   string `json:"detail"`
	TurnOn   bool   `json:"turnOn"`   // What the switch does next
	Question string `json:"question"` // Asked before doing it
}

type Totals struct {
	Count  int    `json:"count"`
	Size   int64  `json:"size"`
	Latest string `json:"latest"`
	Newest int64  `json:"newest"` // Size of the latest file
}

type Disk struct {
	Total int64 `json:"total"`
	Free  int64 `json:"free"`
}

// State is everything the dashboard shows.
type State struct {
	Summary    Summary   `json:"summary"`
	Uptime     string    `json:"uptime"`
	Clock      string    `json:"clock"`
	Interfaces []Link    `json:"interfaces"`
	Measured   bool      `json:"measured"` // False in the first reading, which has no rates
	Services   []Service `json:"services"`
	Bridge     Service   `json:"bridge"`
	Folder     string    `json:"folder"`
	Limit      int64     `json:"limit"`
	Captures   Totals    `json:"captures"`
	Archived   Totals    `json:"archived"`
	Disk       *Disk     `json:"disk"`
}

type counters struct{ at, rx, tx float64 }

// One script, so a refresh is a single round trip. The lines that start with
// @ are the ones that collect reads by name.
const collectScript = `
captures=$1 archive=$2 bridge=$3 units="$4 $5 $6"; shift 6
number() { cat "$1" 2>/dev/null || echo 0; }  # carrier fails on a disabled interface
totals() {
    find "$@" -type f \( -name '*.pcapng' -o -name '*.pcap' \) -printf '%s %T@ %f\n' 2>/dev/null |
        awk '{ sum += $1; if ($2 > newest) { newest = $2; size = $1; sub(/^[^ ]+ [^ ]+ /, ""); name = $0 } }
             END { printf "%d %.0f %.0f %s\n", NR, sum, size, name }'
}
echo "@time $(cut -d ' ' -f 1 /proc/uptime) $(date '+%F %T')"
for name in "$@"; do
    dir=/sys/class/net/$name
    [ -d "$dir" ] && echo "@link $name $(number $dir/flags) $(number $dir/carrier)" \
        "$(number $dir/statistics/rx_bytes) $(number $dir/statistics/tx_bytes)"
done
echo "@ports $(ovs-vsctl --timeout=5 list-ports "$bridge" 2>/dev/null | tr '\n' ' ')"
if found=$(ovs-vsctl --timeout=5 --format=json --columns=name,statistics list Mirror 2>/dev/null); then
    echo "@mirrors $found"
fi
echo "@captures $(totals "$captures" -maxdepth 1)"
echo "@archived $(totals "$archive" -mindepth 2 -maxdepth 2)"
[ -d "$captures" ] || captures=/
echo "@disk $(stat -f -c '%S %b %a' "$captures")"
for unit in $units; do
    echo "@unit $unit"
    systemctl show "$unit" -p ` + unitProperties + `
done
exit 0`

// Collect reads the state of the server. The rates are the average since the
// previous call, so the first one reports 0.
func (s *Server) Collect(ctx context.Context) (*State, error) {
	args := []string{"-c", collectScript, "sh", CaptureDir, ArchiveDir, bridge, captureUnit, pruneTimer, pruneUnit}
	for _, i := range interfaces {
		args = append(args, i.name)
	}
	out, err := s.host.Run(ctx, "sh", args...)
	if err != nil {
		return nil, err
	}
	return s.parse(out)
}

func (s *Server) parse(out string) (*State, error) {
	facts := map[string]string{}
	links := map[string][]string{}
	units := map[string]map[string]string{}
	unit := ""
	for line := range strings.Lines(out) {
		name, value, _ := strings.Cut(strings.TrimRight(line, "\n"), " ")
		switch {
		case name == "@link":
			if fields := strings.Fields(value); len(fields) == 5 {
				links[fields[0]] = fields[1:]
			}
		case name == "@unit":
			unit = value
			units[unit] = map[string]string{}
		case strings.HasPrefix(name, "@"):
			facts[name[1:]] = value
		case units[unit] != nil:
			if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
				units[unit][key] = value
			}
		}
	}

	now := strings.Fields(facts["time"]) // Uptime, date and time
	if len(now) != 3 {
		return nil, errors.New("the server sent an unexpected answer")
	}
	uptime, _ := strconv.ParseFloat(now[0], 64)
	minutes := int(uptime) / 60
	state := &State{
		Uptime: fmt.Sprintf("%dd %dh %dm", minutes/1440, minutes/60%24, minutes%60),
		Clock:  now[2],
		Folder: CaptureDir, Limit: captureLimit,
		Captures: totals(facts["captures"]), Archived: totals(facts["archived"]),
	}
	var block, blocks, free int64
	if n, _ := fmt.Sscan(facts["disk"], &block, &blocks, &free); n == 3 && blocks > 0 {
		state.Disk = &Disk{Total: block * blocks, Free: block * free}
	}

	state.Measured = len(s.previous) > 0
	status := map[string]string{}
	for _, i := range interfaces {
		row := Link{Name: i.name, Role: i.role}
		row.Status, row.Level = linkStatus(links[i.name])
		row.RX, row.TX = s.rates(i.name, uptime, links[i.name])
		status[i.name] = row.Status
		state.Interfaces = append(state.Interfaces, row)
	}

	state.Services = services(facts, status, units, now[1])
	state.Bridge = bridgeState(strings.Fields(facts["ports"]), status)
	state.Summary = summary(state)
	return state, nil
}

func totals(text string) Totals {
	fields := strings.SplitN(text, " ", 4)
	if len(fields) != 4 {
		return Totals{}
	}
	count, _ := strconv.Atoi(fields[0])
	sum, _ := strconv.ParseInt(fields[1], 10, 64)
	newest, _ := strconv.ParseInt(fields[2], 10, 64)
	return Totals{Count: count, Size: sum, Newest: newest, Latest: fields[3]}
}

// linkStatus reads the flags and the carrier of an interface.
func linkStatus(link []string) (status, level string) {
	if link == nil {
		return "MISSING", Bad
	}
	if flags, _ := strconv.ParseInt(link[0], 0, 64); flags&1 == 0 {
		return "DOWN", Bad
	}
	if link[1] != "1" {
		return "NO CABLE", Warning
	}
	return "UP", Good
}

func (s *Server) rates(name string, at float64, link []string) (rx, tx float64) {
	now := counters{at: at}
	if link != nil {
		now.rx, _ = strconv.ParseFloat(link[2], 64)
		now.tx, _ = strconv.ParseFloat(link[3], 64)
	}
	old, known := s.previous[name]
	s.previous[name] = now
	if !known || now.at <= old.at {
		return 0, 0
	}
	mbps := func(now, old, seconds float64) float64 { return max(0, now-old) * 8 / 1e6 / seconds }
	return mbps(now.rx, old.rx, now.at-old.at), mbps(now.tx, old.tx, now.at-old.at)
}

func services(facts, status map[string]string, units map[string]map[string]string, today string) []Service {
	record := Service{Key: "record", Label: "Record to disk", State: unitState(units[captureUnit])}
	if record.State == On {
		record.Detail = "since " + clock(units[captureUnit]["ActiveEnterTimestamp"], today)
	}

	text, answered := facts["mirrors"]
	found, err := parseMirrors(text)
	mirror := func(key, label, name, port string) Service {
		service := Service{Key: key, Label: label, State: Off}
		packets, exists := found[name]
		switch {
		case !answered || err != nil:
			service.State, service.Detail = Failed, ErrOpenVSwitch.Error()
		case exists:
			service.State, service.Detail = On, thousands(packets)+" packets copied"
			if status[port] != "UP" {
				service.Detail += ", " + strings.ToLower(status[port])
			}
			if status[port] == "DOWN" || status[port] == "MISSING" {
				service.State = Failed
			}
		}
		return service
	}
	mon0 := mirror("mon0", "Local copy (mon0)", "mirror-local", monitor)
	port := mirror("port", "Physical port ("+external+")", "mirror-external", external)

	clean := Service{Key: "clean", Label: "Automatic cleanup", State: unitState(units[pruneTimer])}
	if clean.State == On {
		clean.Detail = "next run " + clock(units[pruneTimer]["NextElapseUSecRealtime"], today)
		if unitState(units[pruneUnit]) == Failed {
			clean.State, clean.Detail = Failed, "see: journalctl -u "+pruneUnit
		}
	}

	list := []Service{record, mon0, port, clean}
	for i := range list {
		list[i].TurnOn = list[i].State != On && list[i].State != Failed
		list[i].Question = question(list[i].Key, list[i].TurnOn, record.State, mon0.State)
	}
	return list
}

func question(key string, on bool, record, mon0 string) string {
	switch {
	case key == "record" && on && mon0 == Off:
		return "Start recording to disk? This also turns on the mon0 copy."
	case key == "record" && on:
		return "Start recording to disk?"
	case key == "record":
		return "Stop recording to disk?"
	case key == "mon0" && on:
		return "Turn on the mon0 copy?"
	case key == "mon0" && record != Off && record != Missing:
		return "Turn off the mon0 copy? Recording will stop too."
	case key == "mon0":
		return "Turn off the mon0 copy?"
	case key == "port" && on:
		return "Turn on " + external + "? Connect only a computer, never a switch."
	case key == "port":
		return "Turn off " + external + "?"
	case on:
		return "Turn on automatic cleanup?"
	}
	return "Turn off cleanup? The disk can fill up."
}

func bridgeState(ports []string, status map[string]string) Service {
	service := Service{Key: "bridge", Label: "Bridge", State: Failed}
	joined := map[string]bool{}
	for _, port := range ports {
		joined[port] = true
	}
	var cables []string
	for _, port := range []string{endpoint, uplink} {
		if status[port] != "UP" {
			cables = append(cables, port)
		}
	}
	switch {
	case !joined[endpoint] || !joined[uplink]:
		service.Detail = bridge + " is missing its ports"
	case cables != nil:
		service.Detail = "check " + strings.Join(cables, " and ")
	default:
		service.State, service.Detail = On, "protected"
	}
	return service
}

func summary(s *State) Summary {
	if s.Bridge.State != On {
		return Summary{"Bridge problem: " + s.Bridge.Detail, Bad}
	}
	state := map[string]string{}
	for _, service := range s.Services {
		if service.State == Failed || service.State == Stopped {
			return Summary{"Problem: " + service.Label, Bad}
		}
		state[service.Key] = service.State
	}
	switch {
	case s.Disk != nil && float64(s.Disk.Free) < float64(s.Disk.Total)*0.05:
		return Summary{"Disk almost full", Bad}
	case state["record"] != On:
		return Summary{"Traffic flows, recording is off", Warning}
	case state["clean"] != On:
		return Summary{"Recording without cleanup", Warning}
	}
	return Summary{"Everything is running", Good}
}

// clock turns "Sun 2026-12-27 20:40:00 CST" into "20:40", with the date if it is not today.
func clock(stamp, today string) string {
	parts := strings.Fields(stamp)
	if len(parts) < 3 || len(parts[2]) < 5 {
		return "-"
	}
	if parts[1] == today {
		return parts[2][:5]
	}
	return parts[1] + " " + parts[2][:5]
}

func thousands(n int64) string {
	text := strconv.FormatInt(n, 10)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

// Capture is one recorded file.
type Capture struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"` // In the time zone of the server
	Archived bool   `json:"archived"`
}

// Captures lists the recorded files and then the archived ones, newest first.
func (s *Server) Captures(ctx context.Context) ([]Capture, error) {
	current, err := s.captures(ctx, CaptureDir, 1)
	if err != nil {
		return nil, err
	}
	archived, err := s.captures(ctx, ArchiveDir, 2)
	return append(current, archived...), err
}

func (s *Server) captures(ctx context.Context, dir string, depth int) ([]Capture, error) {
	level := strconv.Itoa(depth)
	out, err := s.host.Run(ctx, "sh", "-c", `[ -d "$1" ] || exit 0
find "$1" -mindepth "$2" -maxdepth "$2" -type f \( -name '*.pcapng' -o -name '*.pcap' \) \
    -printf '%T@ %s %TY-%Tm-%Td %TH:%TM %p\n' | sort -rn`, "sh", dir, level)
	if err != nil {
		return nil, err
	}
	files := []Capture{}
	for line := range strings.Lines(out) {
		fields := strings.SplitN(strings.TrimRight(line, "\n"), " ", 5)
		if len(fields) != 5 {
			continue
		}
		size, _ := strconv.ParseInt(fields[1], 10, 64)
		files = append(files, Capture{Name: path.Base(fields[4]), Path: fields[4], Size: size,
			Modified: fields[2] + " " + fields[3], Archived: dir == ArchiveDir})
	}
	return files, nil
}
