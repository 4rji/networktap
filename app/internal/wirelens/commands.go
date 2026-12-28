package wirelens

import (
	"path"
	"strings"
)

// Languages of the instructions
const (
	English = "en"
	Spanish = "es"
)

// Guide is a page of instructions with commands to copy. The commands are the
// same in every language, except for their comments.
type Guide struct {
	Title    string    `json:"title"`
	Intro    string    `json:"intro"`
	Sections []Section `json:"sections"`
}

type Section struct {
	Title    string   `json:"title"`
	Note     string   `json:"note"`
	Commands []string `json:"commands"`
}

// translator returns a function that chooses between the two texts.
func translator(language string) func(english, spanish string) string {
	return func(english, spanish string) string {
		if language == Spanish {
			return spanish
		}
		return english
	}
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
func Commands(file, language string) Guide {
	t := translator(language)
	guide := Guide{Title: path.Base(file), Intro: t("Run these on the server.", "Ejecuta esto en el servidor.")}
	if file == "" {
		file = CaptureDir + "/FILE.pcapng"
		guide.Title = t("Traffic commands", "Comandos de tráfico")
		guide.Sections = append(guide.Sections, Section{Title: t("Live traffic", "Tráfico en vivo"), Commands: []string{
			"sudo tcpdump -nn -i mon0",
			"sudo tcpdump -nn -i mon0 host 192.168.1.50",
			"sudo tcpdump -nn -i mon0 'udp port 53'",
			"sudo tshark -i mon0 -Y dns",
			"sudo termshark -i mon0"}})
	}
	guide.Sections = append(guide.Sections,
		Section{Title: t("Choose a file", "Elige un archivo"), Commands: []string{
			"d=" + Quote(path.Dir(file)),
			`f="$d"/` + Quote(path.Base(file))}},
		Section{Title: t("Read it", "Léelo"), Commands: []string{
			`sudo tcpdump -nn -tttt -r "$f" | less`,
			`sudo tcpdump -nn -tttt -r "$f" 'udp port 1194'`,
			`sudo tcpdump -nn -tttt -r "$f" 'tcp port 443 and host 192.168.1.50'`,
			`sudo tshark -r "$f" -Y 'ip.addr == 192.168.1.50'`,
			`sudo termshark -r "$f"`}},
		Section{Title: t("Statistics", "Estadísticas"), Commands: []string{
			`sudo tshark -r "$f" -q -z conv,ip      # ` + t("who talked to whom", "quién habló con quién"),
			`sudo tshark -r "$f" -q -z io,phs       # ` + t("protocols", "protocolos"),
			`sudo tshark -r "$f" -Y dns.qry.name -T fields -e dns.qry.name | sort | uniq -c | sort -rn | head   # ` +
				t("top domains", "dominios más consultados")}},
		Section{Title: t("Copy it for Wireshark", "Cópialo para Wireshark"), Commands: []string{
			`sudo install -o "$USER" -m 600 "$f" ~/capture.pcapng`}},
		Section{Title: t("Capture filters (tcpdump)", "Filtros de captura (tcpdump)"), Commands: []string{
			"host IP    net 192.168.1.0/24    port 53    udp port 1194",
			"arp        icmp                  not port 22",
			"'tcp[tcpflags] & tcp-syn != 0'   # " + t("new TCP connections", "conexiones TCP nuevas")}},
		Section{Title: t("Display filters (tshark, termshark, Wireshark)", "Filtros de visualización (tshark, termshark, Wireshark)"),
			Note:     t("termshark is optional: sudo apt install termshark", "termshark es opcional: sudo apt install termshark"),
			Commands: []string{"ip.addr == IP    tcp.port == 443    udp.port == 1194    dns    tls"}})
	return guide
}

// Analyzer explains how to record on the computer connected to port 4.
func Analyzer(language string) Guide {
	t := translator(language)
	return Guide{
		Title: t("Record on the physical computer", "Guardar en el equipo físico"),
		Intro: t("Run this on the computer connected to port 4. The physical port must be on.",
			"Ejecuta esto en la computadora conectada al puerto 4. El puerto físico debe estar activo."),
		Sections: []Section{
			{Title: t("1. Create the folder and check the free space", "1. Prepara la carpeta y mira cuánto espacio tienes"), Commands: []string{
				"sudo apt install -y wireshark-common tshark tmux",
				"mkdir -p ~/wirelens-captures",
				"df -h ~"}},
			{Title: t("2. Start recording", "2. Empieza a grabar"),
				Note:     t("tmux keeps it running if you close the terminal.", "tmux permite que siga aunque cierres la terminal."),
				Commands: []string{"tmux new -s wirelens"}},
			{Title: t("3. Inside tmux", "3. Ya dentro de tmux"),
				Note: t("The first line finds the USB adapter. It keeps the last 100 files of 500 MB: 50 GB at most.",
					"La primera línea busca el adaptador USB. Conserva los últimos 100 archivos de 500 MB: 50 GB como máximo."),
				Commands: []string{
					`i=$(ls /sys/class/net | grep '^enx' | head -1); echo "$i"`,
					`sudo dumpcap -q -B 128 -i "$i" -b filesize:500000 -b files:100 -w ~/wirelens-captures/externo.pcapng`}},
		},
	}
}
