#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Real traffic against the gate: a machine with real Docker containers, a
# router with forwarded ports, a stranger on the internet and a device at
# home. The router is tried both ways: showing where a visitor comes from,
# and hiding it behind its own address. Also a tunnel's program, which may
# only reach the game ports it is for, and the gates, which shut everything.
# Usage: run.sh BASE_IMAGE HEARTHKEEP_DEB
set -euo pipefail
base="$1" deb="$(realpath "$2")"
here="$(cd "$(dirname "$0")" && pwd)"
img="hk-gate-$(basename "$base" | tr -c 'a-z0-9\n' '-')"
m="$img"
H=10.77.0 W=198.18.0 # the home, and "the internet"
# shellcheck disable=SC2086
docker build -q ${BUILD_ARGS:-} --build-arg BASE="$base" -t "$img" "$here" >/dev/null
clean() { docker rm -fv "$m" >/dev/null 2>&1 || true; }
clean
finish() {
  code=$?
  if [ $code -ne 0 ]; then
    docker exec "$m" journalctl -u 'hearthkeep*' --no-pager -n 40 -o short || true
    docker exec "$m" nft list table inet hearthkeep || true
  fi
  clean
  exit $code
}
trap finish EXIT
ok() { echo "ok: $*"; }
die() { echo "FAIL: $*" >&2; exit 1; }

docker run -d --name "$m" --hostname machine --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  -v /var/lib/docker --network none -v "$deb:/hk.deb:ro" "$img" >/dev/null

in_m() { docker exec "$m" "$@"; }
booted() {
  for _ in $(seq 120); do
    case "$(in_m systemctl is-system-running 2>/dev/null || true)" in running|degraded) return ;; esac
    sleep 0.5
  done
  die "the machine does not start"
}
booted
in_m dpkg -i /hk.deb >/dev/null 2>&1 || die "install"

# The router, a device at home and a stranger each get a network of their own
# inside the machine's container, joined by cables:
#   machine --- router (with the home's switch) --- stranger
#                  \\-- device
cables() {
  docker exec -i "$m" bash -e <<C
for n in router device outside; do ip netns add \$n; ip -n \$n link set lo up; done
R="ip -n router"
\$R link add lan type bridge; \$R addr add $H.1/24 dev lan; \$R link set lan up
ip link add eth0 type veth peer name m netns router
ip -n device link add eth0 type veth peer name d netns router
ip -n outside link add eth0 type veth peer name wan netns router
for p in m d; do \$R link set dev \$p master lan up; done
\$R addr add $W.1/24 dev wan; \$R link set wan up
ip addr add $H.10/24 dev eth0; ip link set eth0 up; ip route add default via $H.1
ip -n device addr add $H.20/24 dev eth0; ip -n device link set eth0 up; ip -n device route add default via $H.1
ip -n outside addr add $W.50/24 dev eth0; ip -n outside link set eth0 up
ip netns exec router sysctl -qw net.ipv4.ip_forward=1
ip netns exec router busybox httpd -p 5000
ip netns exec device busybox httpd -p 80
ip netns exec outside busybox httpd -p 80
C
}
cables

# The router is the way out, and lets some ports in.
router() { # router shows|hides
  docker exec -i "$m" ip netns exec router nft -f - <<R
flush ruleset
table ip nat {
  chain pre { type nat hook prerouting priority dstnat;
    ip daddr $W.1 tcp dport { 8420, 2022, 25565, 25566, 25570 } dnat to $H.10
    ip daddr $W.1 udp dport { 25565, 25570 } dnat to $H.10
  }
  chain post { type nat hook postrouting priority srcnat;
    ip saddr $H.0/24 ip daddr != $H.0/24 masquerade
    $([ "$1" = shows ] || echo "ip daddr $H.10 ct status dnat masquerade")
  }
}
R
}
router shows

# Two game servers: one on a new network, one on a network from before 3.0.
# They answer TCP with busybox, and say what they hear on UDP back with perl.
echo_udp='socket(S,2,2,17); bind(S,pack("S n x12",2,$ARGV[0])) || die; while($a=recv(S,$b,99,0)){send(S,$b,0,$a)}'
in_m sh -c 'mkdir -p /g/bin && cp /bin/busybox /usr/bin/perl /g/bin/ && ldd /usr/bin/perl | grep -o "/[^ ]*" | xargs cp -L --parents -t /g &&
  tar -C /g -c . | docker import - game' >/dev/null
in_m docker network create -o com.docker.network.bridge.name=hkg-newserv1 new >/dev/null
in_m docker network create old >/dev/null
old="br-$(in_m docker network inspect old -f '{{.Id}}' | cut -c1-12)"
in_m docker run -d --restart always --name new --network new -p 25565:80 -p 25565:81/udp game \
  /bin/busybox sh -c '/bin/perl -e "$0" 81 & exec /bin/busybox httpd -f -p 80' "$echo_udp" >/dev/null
in_m docker run -d --restart always --name old --network old -p 25566:80 game /bin/busybox httpd -f -p 80 >/dev/null

# A program for a tunnel, on its own network as the panel makes it.
in_m docker network create -o com.docker.network.bridge.name=hkt-playit tunnel >/dev/null
in_m docker run -d --restart always --name tunnel --network tunnel game /bin/busybox sleep 1d >/dev/null
tgw="$(in_m docker network inspect tunnel -f '{{(index .IPAM.Config 0).Gateway}}')"
# Something for players that the machine itself answers, as the door of a
# sleeping server does.
door() {
  in_m systemd-run -q --unit door-tcp busybox httpd -f -p 25570
  in_m systemd-run -q --unit door-udp perl -e "$echo_udp" 25570
}
door

# Whether a connection is made; what is said on it does not matter.
reach() { in_m ip netns exec "$1" timeout "$wait" bash -c "exec 3<>/dev/tcp/$2/$3" 2>/dev/null; } # reach WHO HOST PORT
game() { in_m docker exec "$1" /bin/busybox nc -w "$wait" "$2" "$3" </dev/null >/dev/null 2>&1; }
# bash reads a letter at a time, and the rest of that packet is gone.
echoes() { in_m ip netns exec "$1" timeout "$wait" bash -c "exec 3<>/dev/udp/$2/$3; echo hi >&3; read -r -t 1 l <&3; [ \"\$l\" = h ]" 2>/dev/null; } # echoes WHO HOST PORT
# Everything here is one machine, so what is let through answers at once.
yes_() { local t="$1" wait=3; shift; "$@" || die "$t: blocked"; ok "$t"; }
no_() { local t="$1" wait=1; shift; if "$@"; then die "$t: gets through"; fi; ok "$t"; }

ask() { in_m runuser -u hearthkeep -- curl -sS --unix-socket /run/hearthkeep/helper.sock -d "$1" http://h/v1/gate; }
gate() { # gate DESCRIPTION JQ_TEST REQUEST
  local out; out="$(ask "$3")"
  jq -e "$2" <<<"$out" >/dev/null || die "$1: $out"
  ok "$1"
}
panel_up() { for _ in $(seq 60); do in_m curl -sf -o /dev/null http://127.0.0.1:8420/healthz && return; sleep 0.5; done; die "the panel does not start"; }
panel_up

# The panel as its owner uses it, from the device at home.
at_home() { in_m ip netns exec device curl -sS -m 20 -b /root/jar -c /root/jar -H 'Content-Type: application/json' "$@"; }
csrf=
api() { # api METHOD PATH [BODY]
  at_home -X "$1" -H "X-CSRF-Token: $csrf" -d "${3:-}" "http://$H.10:8420/api/v1$2"
}
click() { # click DESCRIPTION JQ_TEST METHOD PATH [BODY]
  local what="$1" want="$2" out; shift 2
  out="$(api "$@")"
  jq -e "$want" <<<"$out" >/dev/null || die "$what: $out"
  ok "$what"
}

echo "--- a new installation"
in_m systemctl restart hearthkeep; panel_up
yes_ "can be set up from anywhere, with the token" in_m ip netns exec outside curl -s -m 3 -o /dev/null "http://$W.1:8420/"
csrf="$(api POST /setup "{\"token\":\"$(in_m hearthkeep setup-token)\",\"username\":\"owner\",\"password\":\"gate-test-password\"}" | jq -r .csrfToken)"
click "the panel says so" '.panelLocal and .fence and .firewall=="ok"' GET /safety/gate
sleep 1
no_ "set up at home: closed to a stranger" reach outside $W.1 8420
yes_ "and open to someone at home" reach device $H.10 8420
in_m nft delete table inet hearthkeep
no_ "even without the firewall, the panel refuses a stranger" in_m ip netns exec outside curl -s -m 3 -o /dev/null "http://$W.1:8420/"
no_ "and so does file access" in_m ip netns exec outside timeout 3 bash -c "exec 3<>/dev/tcp/$W.1/2022; read -r l <&3; [ -n \"\$l\" ]"

echo "--- everything switched off"
click "fence off" '.fence|not' PUT /safety/gate/fence '{"on":false}'
click "panel open" '.panelLocal|not' POST /safety/gate/open-panel
yes_ "a stranger reaches the panel through the router" reach outside $W.1 8420
yes_ "a stranger reaches the game" reach outside $W.1 25565
yes_ "a game server reaches the panel" game new $H.10 8420
yes_ "a stranger reaches files (SFTP)" reach outside $W.1 2022
for g in new old; do
  yes_ "$g server reaches files (SFTP)" game $g $H.10 2022
  yes_ "$g server reaches the router" game $g $H.1 5000
  yes_ "$g server reaches another device" game $g $H.20 80
done
yes_ "one game server reaches another" game new "$(in_m docker network inspect old -f '{{(index .IPAM.Config 0).Gateway}}')" 25566

echo "--- the fence"
gate "fence on" '.fence and .active and (.panelLocal|not)' "{\"action\":\"set\",\"fence\":true,\"bridges\":[\"$old\"],\"panelLocal\":false}"
for g in new old; do
  gw="$(in_m docker network inspect $g -f '{{(index .IPAM.Config 0).Gateway}}')"
  no_ "$g server: panel, by the machine's address" game $g $H.10 8420
  no_ "$g server: panel, by the network's own gateway" game $g "$gw" 8420
  no_ "$g server: files (SFTP)" game $g "$gw" 2022
  no_ "$g server: the router" game $g $H.1 5000
  no_ "$g server: another device" game $g $H.20 80
  yes_ "$g server: the internet" game $g $W.50 80
done
no_ "one game server to another" game new "$(in_m docker network inspect old -f '{{(index .IPAM.Config 0).Gateway}}')" 25566
yes_ "someone at home still plays" reach device $H.10 25565
yes_ "a stranger still plays" reach outside $W.1 25565
yes_ "the panel still reaches its game" in_m curl -s -o /dev/null -m 3 "http://$(in_m docker inspect new -f '{{.NetworkSettings.Networks.new.IPAddress}}')/"
gate "one server may go home" '.exempt==["hkg-newserv1"]' "{\"action\":\"set\",\"fence\":true,\"bridges\":[\"$old\"],\"exempt\":[\"hkg-newserv1\"],\"panelLocal\":false}"
yes_ "exempt server: another device" game new $H.20 80
no_ "the other one still not" game old $H.20 80

for how in shows hides; do
  echo "--- the panel for home only, a router that $how the visitor"
  router $how
  gate "open again" '.panelLocal|not' '{"action":"set","fence":true,"panelLocal":false}'
  yes_ "before: a stranger reaches the panel" reach outside $W.1 8420
  gate "closed for good" '.panelLocal and .active' '{"action":"set","fence":true,"panelLocal":true}'
  no_ "a stranger: panel" reach outside $W.1 8420
  no_ "a stranger: files (SFTP)" reach outside $W.1 2022
  yes_ "a stranger still plays" reach outside $W.1 25565
  yes_ "someone at home: panel" reach device $H.10 8420
  yes_ "someone at home: files (SFTP)" reach device $H.10 2022
  yes_ "the machine itself: panel" in_m curl -sf -o /dev/null http://127.0.0.1:8420/healthz
done

echo "--- a tunnel"
T='{"protocol":"tcp","port":25565}'
gate "for one game" '.active' "{\"action\":\"set\",\"fence\":true,\"panelLocal\":false,\"tunnel\":[$T]}"
yes_ "the tunnel reaches its game" game tunnel "$tgw" 25565
yes_ "the tunnel reaches the internet" game tunnel $W.50 80
for a in "$tgw" $H.10; do
  no_ "the tunnel: a game it is not for, at $a" game tunnel "$a" 25566
  no_ "the tunnel: the panel, at $a" game tunnel "$a" 8420
  no_ "the tunnel: files (SFTP), at $a" game tunnel "$a" 2022
  no_ "the tunnel: a sleeping server it is not for, at $a" game tunnel "$a" 25570
done
no_ "the tunnel: the router" game tunnel $H.1 5000
no_ "the tunnel: another device" game tunnel $H.20 80
no_ "the tunnel: the game's own network, past its published port" game tunnel "$(in_m docker inspect new -f '{{.NetworkSettings.Networks.new.IPAddress}}')" 80
gate "for a sleeping server" '.active' "{\"action\":\"set\",\"fence\":true,\"panelLocal\":false,\"tunnel\":[{\"protocol\":\"tcp\",\"port\":25570}]}"
yes_ "the tunnel reaches the sleeping server's door" game tunnel "$tgw" 25570
no_ "and the first game no longer" game tunnel "$tgw" 25565
gate "the panel's own port is refused" '.error' '{"action":"set","fence":true,"panelLocal":false,"tunnel":[{"protocol":"tcp","port":8420}]}'
gate "with the fence off" '.fence|not' "{\"action\":\"set\",\"fence\":false,\"panelLocal\":false,\"tunnel\":[$T]}"
no_ "without a fence the tunnel is still fenced in: a device" game tunnel $H.20 80
no_ "and the panel" game tunnel "$tgw" 8420

for how in shows hides; do
  echo "--- the gates, a router that $how the visitor"
  router $how
  doors='"games":[{"protocol":"tcp","port":25570},{"protocol":"udp","port":25570}]'
  gate "open" '.active' "{\"action\":\"set\",\"fence\":true,\"bridges\":[\"$old\"],\"panelLocal\":false}"
  for p in 25565 25566 25570; do yes_ "open: a stranger plays on $p" reach outside $W.1 $p; done
  for p in 25565 25570; do yes_ "open: a stranger plays on $p (UDP)" echoes outside $W.1 $p; done
  # Somebody who is playing at that moment.
  docker exec -i "$m" ip netns exec outside timeout 20 bash -c "exec 3<>/dev/tcp/$W.1/25565; touch /tmp/playing; sleep 3; printf 'GET / HTTP/1.0\r\n\r\n' >&3; read -r -t 3 l <&3 && touch /tmp/answered" &
  for _ in $(seq 20); do in_m test -e /tmp/playing && break; sleep 0.1; done
  gate "closed" '.active and .closed' "{\"action\":\"set\",\"fence\":true,\"bridges\":[\"$old\"],\"panelLocal\":true,\"closed\":true,$doors}"
  for p in 25565 25566 25570 8420 2022; do no_ "closed: a stranger on $p" reach outside $W.1 $p; done
  for p in 25565 25570; do no_ "closed: a stranger on $p (UDP)" echoes outside $W.1 $p; done
  wait
  no_ "closed: who was playing is cut off" in_m test -e /tmp/answered
  in_m rm -f /tmp/playing /tmp/answered
  for p in 25565 25566 25570 8420 2022; do yes_ "closed: someone at home on $p" reach device $H.10 $p; done
  for p in 25565 25570; do yes_ "closed: someone at home on $p (UDP)" echoes device $H.10 $p; done
  yes_ "closed: a game server still reaches the internet" game new $W.50 80
done

echo "--- the button"
router shows
click "open again" '.panelLocal|not' POST /safety/gate/open-panel
gate "a stranger may play" '.closed|not' '{"action":"read"}'
yes_ "before: a stranger plays" reach outside $W.1 25565
yes_ "before: a stranger reaches the panel" reach outside $W.1 8420
start=$(date +%s%N)
click "close the gates" '.closed and .by=="owner" and ([.steps[]|select(.id=="firewall" or .id=="panel").result]==["done","done"])' POST /safety/gates/close
took=$((($(date +%s%N) - start) / 1000000)); [ $took -lt 10000 ] || die "closing took $took ms"
ok "in $took ms"
no_ "a stranger: the game" reach outside $W.1 25565
no_ "a stranger: the panel" reach outside $W.1 8420
yes_ "someone at home plays" reach device $H.10 25565
click "closing twice is refused" '.status==409' POST /safety/gates/close
in_m nft flush ruleset; in_m systemctl restart docker hearthkeep; panel_up; sleep 1
no_ "after a restart of the panel: a stranger" reach outside $W.1 25565
click "still closed" '.closed' GET /safety/gates
docker restart -t 20 "$m" >/dev/null; booted; cables; router hides; panel_up; door
no_ "after a restart of the machine: a stranger" reach outside $W.1 25565
no_ "after a restart of the machine: a stranger on the panel" reach outside $W.1 8420
yes_ "after a restart of the machine: someone at home" reach device $H.10 8420
router shows
click "open the gates" '.closed==false' POST /safety/gates/open
yes_ "a stranger plays again" reach outside $W.1 25565
yes_ "and the panel is as open as it was" reach outside $W.1 8420

echo "--- the 60-second return"
click "fence on" '.fence and .firewall=="ok"' PUT /safety/gate/fence '{"on":true}'
click "panel open" '.panelLocal|not' POST /safety/gate/open-panel
click "try closing it" '.trialUntil and (.panelLocal|not)' POST /safety/gate/close-panel
grep -q expires <<<"$(in_m nft list set inet hearthkeep panel)" || die "the firewall has no timer"
ok "Linux itself ends it, whatever happens to the panel"
no_ "during the trial: a stranger" reach outside $W.1 8420
yes_ "during the trial: someone at home" reach device $H.10 8420
in_m systemctl kill -s KILL hearthkeep.service hearthkeep-helper.service || true
sleep 61; in_m systemctl start hearthkeep; panel_up
yes_ "not confirmed, everything crashed: open again by itself" reach outside $W.1 8420
no_ "and the fence stayed" game new $H.20 80

echo "--- a restart of the machine"
click "try closing it" '.trialUntil and (.panelLocal|not)' POST /safety/gate/close-panel
click "and confirm" '.panelLocal and (.trialUntil|not)' POST /safety/gate/confirm
docker restart -t 20 "$m" >/dev/null; booted; cables; router hides; panel_up
# The panel has its rules loaded again when it starts, so the service can be
# "activating" just now. It has no ExecStop: the rules stay meanwhile.
state=
for _ in $(seq 40); do
  in_m nft list table inet hearthkeep >/dev/null || die "the rules were gone after a restart"
  state="$(in_m systemctl is-active hearthkeep-gate || true)"
  case "$state" in active|failed) break ;; esac
  sleep 0.25
done
[ "$state" = active ] || die "the gate service is $state, not active"
grep -q hearthkeep <<<"$(in_m systemctl --no-pager list-units --failed)" && die "a failed service"
grep -i "ordering cycle" <<<"$(in_m journalctl -b --no-pager)" && die "the services wait for each other"
no_ "after a restart: a stranger" reach outside $W.1 8420
no_ "after a restart: a game server to a device" game new $H.20 80
yes_ "after a restart: someone at home" reach device $H.10 8420

echo "--- the way back"
in_m systemctl stop hearthkeep # or it repairs this before we can look
in_m nft flush ruleset; in_m systemctl restart docker
gate "an emptied firewall is noticed" '.active|not' '{"action":"read"}'
in_m systemctl restart hearthkeep-gate
gate "and put back" '.active and .panelLocal' '{"action":"read"}'
in_m nft flush ruleset; in_m systemctl start hearthkeep; panel_up; sleep 1
gate "the panel puts it back by itself" '.active and .panelLocal' '{"action":"read"}'
in_m hearthkeep open-panel >/dev/null; panel_up
yes_ "the emergency command opens the panel" in_m ip netns exec outside curl -s -m 3 -o /dev/null "http://$W.1:8420/"
for _ in $(seq 20); do ask '{"action":"read"}' | jq -e .active >/dev/null && break; sleep 0.5; done
gate "the fence is back, the panel stays open" '.active and .fence and (.panelLocal|not)' '{"action":"read"}'
gate "ordinary interfaces are refused" '.error|contains("not a game")' '{"action":"set","fence":true,"bridges":["eth0"],"panelLocal":false}'
in_m dpkg -r hearthkeep >/dev/null 2>&1; grep -q hearthkeep <<<"$(in_m nft list tables)" && die "rules left after removing the package"
ok "removing the package removes the rules"
echo "all good on $base"
