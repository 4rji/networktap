# WireLens — Installation and Configuration

Documentation: <https://docs.4rji.com/networktap>

## Tech Specs

Reference hardware used for this build.

| Component | Details |
|---|---|
| System | Qotom Fanless Mini PC |
| CPU | Intel Core i5-5200U, 2 cores / 4 threads, 2.20 GHz base, 2.70 GHz max |
| Architecture | x86_64 |
| CPU Cache | 64 KiB L1d, 64 KiB L1i, 512 KiB L2, 3 MiB L3 |
| CPU Features | VT-x, AES-NI, AVX2 |
| Memory | 8 GB (7.7 GiB usable) |
| Storage | 240 GB (223.6 GiB) |
| Network | 4 × Intel I211 Gigabit Ethernet (rev 03) |

### Network Interfaces

| Linux Interface | PCI Address | Controller |
|---|---|---|
| `enp1s0` | `01:00.0` | Intel I211 |
| `enp2s0` | `02:00.0` | Intel I211 |
| `enp3s0` | `03:00.0` | Intel I211 |
| `enp4s0` | `04:00.0` | Intel I211 |

### Disk Layout

| Partition | Size | Mount Point |
|---|---|---|
| `sda1` | 976 MiB | `/boot/efi` |
| `sda2` | 214.7 GiB | `/` |
| `sda3` | 7.9 GiB | swap |

## Quick Install

Scripted version of the phases below. Install Debian first ([Phase 1, step 1](#1-install-debian)) and connect the cables:

| Physical Port | Interface | Connect to |
|---|---|---|
| 1 | `enp1s0` | Management network (SSH) |
| 2 | `enp2s0` | Monitored device |
| 3 | `enp3s0` | Router or switch |
| 4 | `enp4s0` | Analyzer computer (optional, see Step 6) |

If your interfaces have different names, change them in `scripts/` and `systemd/` before starting.

### Step 0 — Download the Repository

```bash
sudo apt install -y git
git clone https://github.com/4rji/networktap.git
cd networktap
```

### Step 1 — Install Dependencies

```bash
sudo ./scripts/01-install-dependencies.sh
```

### Step 2 — Create the Bridge

```bash
sudo ./scripts/02-setup-bridge.sh
```

Check that the monitored device still has network access before continuing.

### Step 3 — Create the Mirror

```bash
sudo ./scripts/03-setup-mirror.sh
sudo tcpdump -ni mon0 -c 20
```

### Step 4 — Keep the Interfaces Up After Reboot

```bash
sudo ./scripts/04-install-network-service.sh
systemctl status wirelens-net --no-pager
```

### Step 5 — Start Recording

```bash
sudo ./scripts/05-install-capture.sh
systemctl status wirelens-capture --no-pager
sudo ls -lh /var/lib/wirelens/captures/
```

### Step 6 — Mirror to an External Analyzer (Optional)

```bash
sudo ./scripts/06-setup-external-mirror.sh
```

> Connect only a computer to port 4. Connecting it to a switch or router would send the copied traffic back into the network.

### Step 7 — Install the Dashboard

```bash
sudo ./scripts/07-install-dashboard.sh
wirelens
```

### Repository Files

| File | Purpose |
|---|---|
| `scripts/01-install-dependencies.sh` | Installs packages and enables services |
| `scripts/02-setup-bridge.sh` | Creates `br-tap` with `enp2s0` and `enp3s0` |
| `scripts/03-setup-mirror.sh` | Creates `mon0` and the local mirror |
| `scripts/04-install-network-service.sh` | Installs `wirelens-net.service` |
| `scripts/05-install-capture.sh` | Installs continuous capture and cleanup |
| `scripts/06-setup-external-mirror.sh` | Mirrors the traffic to `enp4s0` (optional) |
| `scripts/07-install-dashboard.sh` | Installs the `wirelens` command |
| `scripts/wirelens` | Terminal dashboard |
| `scripts/wirelens-prune` | Deletes the oldest captures above 150 GB |
| `systemd/` | Service and timer units used by the scripts |
| `app/` | [Mac app](app/README.md): the dashboard over SSH |

The following phases explain the same installation manually, command by command.

## Phase 1 — System Preparation

### Hardware Requirements

- Qotom Fanless Mini PC
- Intel Core i5-5200U
- 4 × Gigabit Ethernet interfaces
- 4 GB RAM minimum recommended
- SSD for operating system and packet storage

### 1. Install Debian

Download [Debian 13 Netinst](https://www.debian.org/distrib/netinst).

During installation, configure:

| Setting | Value |
|---|---|
| Hostname | wirelens |
| Network | DHCP |
| Management | Physical Port 1 |
| Desktop Environment | None |
| SSH Server | Enabled |
| Standard System Utilities | Enabled |

### 2. Update the System

```bash
sudo apt update
sudo apt full-upgrade -y
```

### 3. Install Dependencies

```bash
sudo apt install -y \
    openvswitch-switch \
    wireshark-common \
    tshark \
    tcpdump \
    ethtool \
    iproute2 \
    pciutils \
    smartmontools \
    chrony \
    htop
```

### 4. Verify Hardware

```bash
lscpu
free -h
lsblk
df -h /
lspci | grep -i ethernet
```

### 5. Identify Network Interfaces

```bash
ip -br link
ip -br addr
```

Identify the physical Ethernet ports by blinking each port's LED for 5 seconds:

```bash
sudo ethtool -p enp2s0 5
sudo ethtool -p enp3s0 5
sudo ethtool -p enp4s0 5
```

### 6. Network Interface Assignment

| Physical Port | Interface | Role | IP Configuration |
|---|---|---|---|
| 1 | `enp1s0` | SSH Management | DHCP or Static |
| 2 | `enp2s0` | Monitored Device | None |
| 3 | `enp3s0` | Network Uplink | None |
| 4 | `enp4s0` | Traffic Mirror | None |

### 7. Enable and Verify Services

```bash
sudo systemctl enable --now openvswitch-switch
sudo systemctl enable --now chrony
```

```bash
systemctl status openvswitch-switch
systemctl status chrony
ovs-vsctl --version
dumpcap --version
sudo ovs-vsctl show
```

## Phase 2 — Transparent Layer 2 Bridge

### 1. Create the Open vSwitch Bridge

```bash
sudo ovs-vsctl --may-exist add-br br-tap
```

### 2. Attach Network Interfaces

```bash
sudo ovs-vsctl --may-exist add-port br-tap enp2s0
sudo ovs-vsctl --may-exist add-port br-tap enp3s0
```

### 3. Bring Interfaces Online

```bash
sudo ip link set enp2s0 up
sudo ip link set enp3s0 up
sudo ip link set br-tap up
```

### 4. Verify Bridge Configuration

```bash
sudo ovs-vsctl show
sudo ovs-vsctl list-ports br-tap
sudo ovs-ofctl show br-tap
ip -br link
ip -br addr
```

### 5. Physical Network Topology

```text
                 Management
                     |
                 enp1s0
                     |
              +-------------+
Endpoint -----| enp2s0      |
              |             |
              |   br-tap    |
              |             |
Router -------| enp3s0      |
              |             |
Analyzer -----| enp4s0      | (Reserved)
              +-------------+
                 WireLens
```

### 6. Verify Physical Connectivity

```bash
sudo ethtool enp2s0
sudo ethtool enp3s0
```

### 7. Verify Bridge Forwarding Statistics

```bash
sudo ovs-ofctl dump-ports br-tap
sudo ovs-appctl fdb/show br-tap
```

### 8. Rollback Configuration

Remove the bridge and its associated ports if necessary.

```bash
sudo ovs-vsctl --if-exists del-br br-tap
```

This interrupts traffic between the monitored endpoint and the upstream network. The management interface remains independent.

## Phase 3 — Traffic Mirroring

In the commands below, replace `ENDPOINT_IP` with the IP address of the monitored device.

### 1. Verify Traffic Across the Bridge

Run this on WireLens, then ping an external address from the monitored device:

```bash
sudo tcpdump -ni any icmp and host ENDPOINT_IP
```

Each packet must appear twice: once entering `enp2s0` or `enp3s0`, and once leaving through the other port.

### 2. Create the Local Monitoring Interface

```bash
sudo ovs-vsctl --may-exist add-port br-tap mon0 \
    -- set Interface mon0 type=internal

sudo ip link set mon0 up
```

### 3. Disable IPv6 on the Monitoring Interface

`mon0` must exist before applying this setting.

```bash
echo 'net.ipv6.conf.mon0.disable_ipv6 = 1' \
    | sudo tee -a /etc/sysctl.d/99-wirelens.conf

sudo sysctl -p /etc/sysctl.d/99-wirelens.conf
```

### 4. Configure Local Traffic Mirroring

Run this command only once. Check for an existing mirror first with `sudo ovs-vsctl list Mirror`.

```bash
sudo ovs-vsctl \
    -- --id=@p2 get Port enp2s0 \
    -- --id=@p3 get Port enp3s0 \
    -- --id=@mon get Port mon0 \
    -- --id=@m create Mirror name=mirror-local \
       select-src-port=@p2,@p3 output-port=@mon \
    -- add Bridge br-tap mirrors @m
```

Only incoming traffic from both ports is selected, so forwarded packets are not duplicated.

### 5. Verify Mirrored Traffic

```bash
sudo ovs-vsctl list Mirror
ip -s link show mon0
sudo tcpdump -ni mon0 -c 20
```

Limit the output to the monitored device:

```bash
sudo tcpdump -ni mon0 -c 20 host ENDPOINT_IP
```

Each packet must appear only once. Broadcast and multicast traffic from the network is also captured.

### 6. Keep Interfaces Up After Reboot

Open vSwitch restores the bridge, `mon0` and the mirror on boot, but not the state of the interfaces. This service brings them up:

```bash
sudo tee /etc/systemd/system/wirelens-net.service >/dev/null <<'EOF'
[Unit]
Description=WireLens - bring up bridge interfaces and mon0
After=openvswitch-switch.service
Requires=openvswitch-switch.service
PartOf=openvswitch-switch.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=ip link set enp2s0 up
ExecStart=ip link set enp3s0 up
ExecStart=ip link set br-tap up
ExecStart=ip link set mon0 up
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now wirelens-net
```

Reboot, then verify:

```bash
systemctl status wirelens-net --no-pager
ip -br link
sudo ovs-vsctl list Mirror
sudo tcpdump -ni mon0 -c 5
```

### 7. Mirror to an External Analyzer (Optional)

Sends the same traffic as `mon0` out through `enp4s0`, so another computer can analyze it. Both mirrors work at the same time.

- Connect only a computer to this port, never a switch or router.
- The port is receive-only for the analyzer: it provides no IP address or internet access.
- Copies are limited to 1 Gbps. If both directions together exceed that, some copies are lost, but the real traffic is not.
- Anyone connected to this port can see the mirrored traffic.

Disable IPv6 so WireLens does not send its own traffic to the analyzer:

```bash
echo 'net.ipv6.conf.enp4s0.disable_ipv6 = 1' \
    | sudo tee -a /etc/sysctl.d/99-wirelens.conf

sudo sysctl -p /etc/sysctl.d/99-wirelens.conf
```

Create the mirror. Run this command only once:

```bash
sudo ovs-vsctl \
    -- --may-exist add-port br-tap enp4s0 \
    -- --id=@p2 get Port enp2s0 \
    -- --id=@p3 get Port enp3s0 \
    -- --id=@out get Port enp4s0 \
    -- --id=@m create Mirror name=mirror-external \
       select-src-port=@p2,@p3 output-port=@out \
    -- add Bridge br-tap mirrors @m

sudo ip link set enp4s0 up
```

Keep the port up after a reboot:

```bash
sudo mkdir -p /etc/systemd/system/wirelens-net.service.d
sudo tee /etc/systemd/system/wirelens-net.service.d/external-mirror.conf >/dev/null <<'EOF'
[Service]
ExecStart=-ip link set enp4s0 up
EOF
sudo systemctl daemon-reload
```

Verify:

```bash
sudo ovs-vsctl list Mirror
ip -s link show enp4s0
```

Remove the external mirror:

```bash
sudo ovs-vsctl \
    -- --id=@m get Mirror mirror-external \
    -- remove Bridge br-tap mirrors @m \
    -- --if-exists del-port br-tap enp4s0
sudo rm /etc/systemd/system/wirelens-net.service.d/external-mirror.conf
sudo systemctl daemon-reload
```

## Phase 4 — Automated Packet Capture

> Captures contain private network traffic. Only monitor devices you are authorized to monitor, and never commit capture files to this repository.

### 1. Test a Manual Capture

```bash
sudo mkdir -p /var/lib/wirelens/captures
sudo chmod 700 /var/lib/wirelens/captures
sudo dumpcap -i mon0 -a duration:30 -w /var/lib/wirelens/captures/test.pcapng
```

### 2. Create the Capture Service

A new file starts every hour, or earlier if the current one reaches 500 MB. `-B 128` sets a 128 MiB capture buffer; the 2 MiB default lost packets at 900 Mbps (see [Phase 5](#phase-5--packet-loss-validation)).

```bash
sudo tee /etc/systemd/system/wirelens-capture.service >/dev/null <<'EOF'
[Unit]
Description=WireLens - continuous capture on mon0
After=wirelens-net.service
Requires=wirelens-net.service

[Service]
ExecStart=/usr/bin/dumpcap -q -B 128 -i mon0 -b filesize:500000 -b interval:3600 -w /var/lib/wirelens/captures/wirelens.pcapng
UMask=0077
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
```

### 3. Create the Cleanup Script

Deletes the oldest captures when the total exceeds 150 GB.

```bash
sudo tee /usr/local/sbin/wirelens-prune >/dev/null <<'EOF'
#!/usr/bin/env bash
# Delete the oldest captures when the total exceeds the limit.
set -euo pipefail
dir=${1:-/var/lib/wirelens/captures}
max=${2:-150000000000}

list=$(find "$dir" -maxdepth 1 -type f -name 'wirelens_*.pcapng' -printf '%T@ %s %p\n' | sort -n)
[[ -n $list ]] || exit 0
total=$(awk '{s += $2} END {printf "%.0f", s}' <<<"$list")

# The last line is the file being written: never delete it.
while read -r _ size file; do
    ((total > max)) || break
    rm -- "$file"
    total=$((total - size))
    echo "Deleted: $file"
done < <(sed '$d' <<<"$list")
EOF
sudo chmod 755 /usr/local/sbin/wirelens-prune
```

### 4. Schedule the Cleanup

```bash
sudo tee /etc/systemd/system/wirelens-prune.service >/dev/null <<'EOF'
[Unit]
Description=WireLens - delete old captures

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/wirelens-prune
EOF

sudo tee /etc/systemd/system/wirelens-prune.timer >/dev/null <<'EOF'
[Unit]
Description=WireLens - periodic capture cleanup

[Timer]
OnCalendar=*:0/5

[Install]
WantedBy=timers.target
EOF
```

### 5. Enable and Verify

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now wirelens-capture.service wirelens-prune.timer
```

```bash
systemctl status wirelens-capture --no-pager
systemctl list-timers wirelens-prune.timer --no-pager
sudo ls -lh /var/lib/wirelens/captures/
df -h /
```

Pause or resume recording:

```bash
sudo systemctl stop wirelens-capture
sudo systemctl start wirelens-capture
```

### 6. Review Captures

Select the most recent capture:

```bash
f=$(sudo sh -c 'ls -t /var/lib/wirelens/captures/wirelens_*.pcapng | head -1')
```

Conversations and protocols:

```bash
sudo tshark -r "$f" -q -z conv,ip | head -30
sudo tshark -r "$f" -q -z io,phs
```

Most requested domains, by DNS and by HTTPS:

```bash
sudo tshark -r "$f" -Y "dns.flags.response == 0" -T fields -e dns.qry.name | sort | uniq -c | sort -rn | head -20
sudo tshark -r "$f" -Y "tls.handshake.extensions_server_name" -T fields -e tls.handshake.extensions_server_name | sort | uniq -c | sort -rn | head -20
```

Traffic of the monitored device:

```bash
sudo tshark -r "$f" -Y "ip.addr == ENDPOINT_IP" | tail -20
```

A warning about a truncated file is normal if it is still being written.

## Phase 5 — Packet Loss Validation

The test sends a known number of UDP packets across the bridge and compares three counts: sent, received and recorded. It needs `iperf3` on the monitored device and on a wired computer on the router side (`SERVER_IP`).

### 1. Prepare WireLens

Pause the normal recording. Keep the `mon0` copy on (key `2` in `wirelens`).

```bash
sudo systemctl stop wirelens-capture
sudo dumpcap -q -B 128 -i mon0 -f "udp dst port 5201" -w /var/lib/wirelens/captures/loss.pcapng
```

### 2. Send the Traffic

On the computer on the router side:

```bash
iperf3 -s
```

On the monitored device:

```bash
iperf3 -c SERVER_IP -u -b 900M -l 1400 -t 30
```

### 3. Compare the Counts

Stop `dumpcap` with `Ctrl+C`, then count the recorded packets:

```bash
sudo capinfos -Mc /var/lib/wirelens/captures/loss.pcapng
```

Compare the result with the total on the `sender` line. One extra packet is expected, because `iperf3` sends one to start the test.

### 4. Resume Recording

```bash
sudo rm /var/lib/wirelens/captures/loss.pcapng
sudo systemctl start wirelens-capture
```

### Results

30-second tests, one direction, 1400-byte UDP datagrams:

| Rate | Capture buffer | Sent | Recorded | Missing from the recording |
|---|---|---|---|---|
| 500 Mbps | 2 MiB (default) | 1,339,330 | 1,339,331 | 0 |
| 900 Mbps | 2 MiB (default) | 2,410,798 | 2,408,124 | 2,675 (0.11%) |
| 900 Mbps | 128 MiB | 2,410,800 | 2,410,801 | 0 |

`iperf3` reported 0 lost datagrams at the receiver in all three tests. In the 900 Mbps tests, the receiver's total was 10 and 80 packets below the sender's, without counting them as lost.

Two-way traffic at full speed and latency under load have not been measured.

## Wi-Fi Lab

WireLens can also record Wi-Fi devices. Connect an access point to the endpoint port, and everything its clients send to the network or the internet crosses the bridge. Nothing changes on the Qotom.

Tested with a UniFi UAP-AC-Lite. It was adopted by its controller through the bridge, and traffic from a Wi-Fi device on a VLAN was captured on the external analyzer.

![UniFi access point, its injector and WireLens](https://docs.4rji.com/img/networktap/IMG_2624.webp)

### 1. Connect the Access Point

```text
Wi-Fi devices ))) Access point ── [POE  injector  LAN] ── enp2s0 ─ WireLens ─ enp3s0 ── Network
```

> **Warning:** Connect only the **LAN** side of the injector to WireLens. The UAP-AC-Lite injector is 24 V passive PoE: it always sends power on the **POE** side and can damage a normal Ethernet port.

The Qotom does not supply PoE, so the access point needs its own injector. Use access point mode, not router mode. A router hides its clients behind one address and may hand out addresses on your network.

### 2. Configure UniFi

1. Adopt the access point. The controller must be reachable from the network on `enp3s0`.
2. Create a Wi-Fi network for the lab, such as `WireLens-Lab`, and broadcast it only from this access point.
3. Remove your other Wi-Fi networks from this access point, so other people's devices are not recorded.
4. Turn off wireless meshing for this access point, so it cannot bypass the cable.

Any network or VLAN works. If you use a VLAN, the switch port connected to `enp3s0` must allow it.

### 3. Verify

Connect a device to the lab Wi-Fi and replace `192.168.1.50` with its address:

```bash
sudo tcpdump -nn -e -i enp2s0 'host 192.168.1.50 or (vlan and host 192.168.1.50)'
```

Traffic on a VLAN shows its number on each line. A plain `host` filter misses it, which is why the filter includes `vlan`.

### 4. Read MQTT Messages

Many home sensors report to an MQTT broker. On port 1883 the messages are normally not encrypted:

```bash
sudo tshark -l -i enp2s0 -Y "mqtt.topic and ip.addr == 192.168.1.50" \
    -T fields -e mqtt.topic -e mqtt.msg 2>/dev/null | python3 -u -c '
import sys
for line in sys.stdin:
    topics, msgs = line.rstrip("\n").split("\t")
    for t, m in zip(topics.split(","), msgs.split(",")):
        print(t, bytes.fromhex(m).decode(errors="replace"))'
```

`tshark` prints each message in hexadecimal. The Python part turns it back into text. Tested with Wi-Fi room sensors that publish JSON.

> Captures can contain MQTT usernames and passwords. Do not share them.

### Limits

- Traffic between two devices on the same access point does not reach the cable, so it is not recorded. To see sensors talking to an MQTT server, connect the server by cable or to another access point, outside `enp2s0`.
- Devices connected to other access points are recorded only when they talk to something behind `enp2s0`.
- To monitor a wired device and the access point together, connect both to a switch on `enp2s0`. Do not connect that switch to the rest of the network, because that creates a loop.

## Dashboard

`wirelens` shows the interfaces, live traffic, services, capture files and disk usage. It asks for `sudo` when needed.

```bash
wirelens              # dashboard, updated every 5 seconds by default
wirelens -i 10        # update every 10 seconds this time
wirelens status       # print the status once
wirelens help         # tcpdump, tshark and termshark examples
```

| Key | Action |
|---|---|
| `1` | Turn recording to disk on or off |
| `2` | Turn the local copy (`mon0`) on or off. Turning it off also stops recording |
| `3` | Turn the physical port (`enp4s0`) on or off |
| `4` | Turn automatic cleanup on or off |
| `A` | Enable all four options with one confirmation. Start local recording, mirror both directions to `mon0` and port 4, and enable the 150 GB cleanup. Connect only an analyzer to port 4. |
| `a` | Archive: stop recording, turn off `mon0` and move all captures to a dated folder. Press `1` to start again |
| `c` | List captures, including archived ones, and show commands for the selected file |
| `f` | Instructions, in Spanish, for recording on the computer connected to port 4 |
| `h` | Show traffic commands |
| `t` | Choose the refresh time, from 1 to 60 seconds. It is remembered |
| `r` | Refresh now |
| `q` | Back or quit |

Changes ask for confirmation and remain after a reboot. Archives are stored in `/var/lib/wirelens/archive`. The automatic cleanup never deletes them and they do not count toward the 150 GB limit, so remove old ones manually.

The bridge cannot be turned off here, because that would disconnect the monitored device.

### Mac App

[`app/`](app/README.md) is the same dashboard as a desktop app that connects over SSH. It adds live charts and downloads captures to the Mac.

![WireLens for Mac](app/screenshots/dashboard.png)

## Implementation Status

| Phase | Status |
|---|---|
| Operating System Installation | ✅ Completed |
| Hardware Identification | ✅ Completed |
| Dependency Installation | ✅ Completed |
| Bridge Creation | ✅ Completed |
| DHCP Passthrough | ✅ Validated |
| Gigabit Full-Duplex Connectivity | ✅ Validated |
| Local Traffic Mirroring | ✅ Completed |
| Physical Traffic Mirroring | ✅ Completed |
| Persistent Interface Configuration | ✅ Completed |
| Automated PCAP Recording | ✅ Completed |
| Storage Rotation | ✅ Completed |
| Terminal Dashboard | ✅ Completed |
| Mac App | 🧪 Tested on Linux against a lab server, not yet on a Mac |
| Packet Loss Validation | ✅ Completed at 900 Mbps, one direction |
| Wi-Fi Lab (UniFi access point) | ✅ Validated |
| Two-Way and Latency Benchmarking | ⏳ Planned |

> Open vSwitch stores bridge configuration persistently in its database. Interface activation is handled by `wirelens-net.service`.
