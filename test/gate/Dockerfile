# A Debian machine with systemd and its own Docker, a router and visitors,
# to test the gate with real traffic.
ARG BASE=debian:13
FROM ${BASE}
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends systemd systemd-sysv dbus curl ca-certificates adduser jq procps \
      nftables iptables iproute2 docker.io busybox-static \
      $(apt-cache show docker-cli >/dev/null 2>&1 && echo docker-cli) >/dev/null \
 && systemctl mask systemd-udevd systemd-logind systemd-networkd-wait-online getty.target console-getty.service
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
