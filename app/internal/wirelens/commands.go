package wirelens

import (
	"path"
	"strings"
)

// Section is a titled group of commands to copy.
type Section struct {
	Title    string   `json:"title"`
	Note     string   `json:"note"`
	Commands []string `json:"commands"`
}

// Quote makes a word safe to paste in a shell.
func Quote(word string) string {
	const safe = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@%+=:,./-_"
	if word != "" && strings.Trim(word, safe) == "" {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
}

// Commands are the traffic commands, to run on the server. With a file they
// are about that file, without the live ones.
func Commands(file string) []Section {
	var sections []Section
	if file == "" {
		file = CaptureDir + "/FILE.pcapng"
		sections = append(sections, Section{Title: "Live traffic", Commands: []string{
			"sudo tcpdump -nn -i mon0",
			"sudo tcpdump -nn -i mon0 host 192.168.1.50",
			"sudo tcpdump -nn -i mon0 'udp port 53'",
			"sudo tshark -i mon0 -Y dns",
			"sudo termshark -i mon0"}})
	}
	return append(sections,
		Section{Title: "Choose a file", Commands: []string{
			"d=" + Quote(path.Dir(file)),
			`f="$d"/` + Quote(path.Base(file))}},
		Section{Title: "Read it", Commands: []string{
			`sudo tcpdump -nn -tttt -r "$f" | less`,
			`sudo tcpdump -nn -tttt -r "$f" 'udp port 1194'`,
			`sudo tcpdump -nn -tttt -r "$f" 'tcp port 443 and host 192.168.1.50'`,
			`sudo tshark -r "$f" -Y 'ip.addr == 192.168.1.50'`,
			`sudo termshark -r "$f"`}},
		Section{Title: "Statistics", Commands: []string{
			`sudo tshark -r "$f" -q -z conv,ip      # who talked to whom`,
			`sudo tshark -r "$f" -q -z io,phs       # protocols`,
			`sudo tshark -r "$f" -Y dns.qry.name -T fields -e dns.qry.name | sort | uniq -c | sort -rn | head   # top domains`}},
		Section{Title: "Copy it for Wireshark", Commands: []string{
			`sudo install -o "$USER" -m 600 "$f" ~/capture.pcapng`}},
		Section{Title: "Capture filters (tcpdump)", Commands: []string{
			"host IP    net 192.168.1.0/24    port 53    udp port 1194",
			"arp        icmp                  not port 22",
			"'tcp[tcpflags] & tcp-syn != 0'   # new TCP connections"}},
		Section{Title: "Display filters (tshark, termshark, Wireshark)",
			Note:     "termshark is optional: sudo apt install termshark",
			Commands: []string{"ip.addr == IP    tcp.port == 443    udp.port == 1194    dns    tls"}})
}

// Analyzer explains how to record on the computer connected to port 4.
func Analyzer() []Section {
	return []Section{
		{Title: "1. Prepara la carpeta y mira cuánto espacio tienes", Commands: []string{
			"sudo apt install -y wireshark-common tshark tmux",
			"mkdir -p ~/wirelens-captures",
			"df -h ~"}},
		{Title: "2. Empieza a grabar", Note: "tmux permite que siga aunque cierres la terminal.", Commands: []string{
			"tmux new -s wirelens"}},
		{Title: "3. Ya dentro de tmux", Note: "La primera línea busca el adaptador USB. Conserva los últimos 100 archivos de 500 MB: 50 GB como máximo.",
			Commands: []string{
				`i=$(ls /sys/class/net | grep '^enx' | head -1); echo "$i"`,
				`sudo dumpcap -q -B 128 -i "$i" -b filesize:500000 -b files:100 -w ~/wirelens-captures/externo.pcapng`}},
	}
}
