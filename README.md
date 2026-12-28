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

## Implementation Status

| Phase | Status |
|---|---|
| Operating System Installation | ✅ Completed |
| Hardware Identification | ✅ Completed |
| Dependency Installation | ✅ Completed |
| Bridge Creation | ✅ Completed |
| DHCP Passthrough Validation | 🟡 Pending |
| Persistent Interface Configuration | 🟡 Pending |
| Traffic Mirroring | ⏳ Planned |
| Automated PCAP Recording | ⏳ Planned |
| Storage Rotation | ⏳ Planned |
| Performance Benchmarking | ⏳ Planned |

> Open vSwitch stores bridge configuration persistently in its database. Interface activation, IP configuration and forwarding behavior must still be verified after reboot.
