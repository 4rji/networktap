# WireLens — Installation Guide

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

## Phase 1 — Operating System Installation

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
lspci | grep -i ethernet
ip -br link
```

### 5. Identify Physical Network Interfaces

Map each physical Ethernet port to its corresponding Linux interface.

| Physical Port | Linux Interface | Role | IP Address |
|---|---|---|---|
| 1 | `enp1s0` | Management | DHCP / Static |
| 2 | TBD | Monitored Endpoint | None |
| 3 | TBD | Network Uplink | None |
| 4 | TBD | Traffic Mirror | None |

### 6. Verify Installed Services

```bash
systemctl status openvswitch-switch
systemctl status chrony
ovs-vsctl --version
dumpcap --version
```

## Upcoming Phases

- Phase 2 — Transparent Layer 2 Bridge
- Phase 3 — Traffic Mirroring
- Phase 4 — Automated Packet Capture
- Phase 5 — Storage and Retention
- Phase 6 — Performance Validation
