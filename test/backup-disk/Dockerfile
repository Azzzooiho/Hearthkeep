# A Debian machine with systemd that notices disks being plugged in.
ARG BASE=debian:13
FROM ${BASE}
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends systemd systemd-sysv udev dbus curl ca-certificates adduser jq procps e2fsprogs nftables >/dev/null \
 && systemctl mask systemd-logind systemd-networkd-wait-online getty.target console-getty.service
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
