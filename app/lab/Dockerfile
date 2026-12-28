FROM debian:13
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    systemd systemd-sysv dbus openssh-server sudo openvswitch-switch wireshark-common tcpdump \
    iproute2 iputils-ping python3 procps kmod
# No kernel module here: OVS runs in user space (datapath_type=netdev)
RUN printf '#!/bin/sh\nexit 0\n' > /usr/share/openvswitch/scripts/ovs-kmod-ctl
RUN systemctl mask systemd-sysctl.service systemd-udevd.service systemd-modules-load.service \
      systemd-logind.service getty.target console-getty.service systemd-journald-audit.socket || true
RUN useradd -m -s /bin/bash tap && echo 'tap:tap-login' | chpasswd && usermod -aG sudo tap
RUN useradd -m -s /bin/bash nosudo && echo 'nosudo:nosudo-login' | chpasswd
RUN printf '#!/bin/sh\nmount -o remount,rw /sys/fs/cgroup\nmount -o remount,rw /proc/sys\nexec /sbin/init\n' > /entry && chmod +x /entry
STOPSIGNAL SIGRTMIN+3
CMD ["/entry"]
