# A Debian machine with systemd, to test installing and updating.
ARG BASE=debian:13
FROM ${BASE}
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends systemd systemd-sysv dbus curl ca-certificates adduser jq procps ufw nftables >/dev/null \
 && systemctl mask systemd-udevd systemd-logind systemd-networkd-wait-online getty.target console-getty.service
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
