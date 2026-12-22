#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Checks, opens and closes ports through the helper with the real ufw and
# nftables, on a Debian container with systemd.
# Usage: run.sh BASE_IMAGE HEARTHKEEP_DEB
set -euo pipefail
base="$1" deb="$(realpath "$2")"
here="$(cd "$(dirname "$0")" && pwd)"
name="hk-firewall-$(basename "$base" | tr -c 'a-z0-9\n' '-')"
# shellcheck disable=SC2086
docker build -q ${BUILD_ARGS:-} --build-arg BASE="$base" -t "$name" "$here/../update" >/dev/null
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  -v "$deb:/hk.deb:ro" "$name" >/dev/null
cleanup() {
  code=$?
  [ $code -eq 0 ] || docker exec "$name" journalctl -u 'hearthkeep-*' --no-pager -n 60 -o short || true
  docker rm -f "$name" >/dev/null 2>&1 || true
  exit $code
}
trap cleanup EXIT
in_c() { docker exec "$name" "$@"; }
ok() { echo "ok: $*"; }
die() { echo "FAIL: $*" >&2; exit 1; }
for _ in $(seq 60); do
  case "$(in_c systemctl is-system-running 2>/dev/null || true)" in running|degraded) break ;; esac
  sleep 0.5
done
in_c dpkg -i /hk.deb >/dev/null 2>&1 || die "install"

# As the panel's user, like the panel itself.
ask() {
  in_c runuser -u hearthkeep -- curl -sS --unix-socket /run/hearthkeep/helper.sock \
    -d "{\"action\":\"$1\",\"protocol\":\"$2\",\"port\":$3,\"direct\":${4:-true}}" http://h/v1/firewall
}
want() { # want DESCRIPTION JQ_TEST ACTION PROTO PORT [DIRECT]
  local out; out="$(ask "$3" "$4" "$5" "${6:-true}")"
  jq -e "$2" <<<"$out" >/dev/null || die "$1: $out"
  ok "$1"
}

want "no firewall: open" '.state=="open" and .firewall==""' check udp 19132
want "without ufw nothing is changed" '.error|contains("by hand")' open udp 19132

in_c sh -c 'ufw allow 22/tcp && ufw deny 25565 && ufw allow 2000/tcp && ufw --force enable' >/dev/null
want "ufw: blocked" '.state=="blocked" and .firewall=="ufw" and .canOpen' check udp 19132
want "ufw: opened" '.state=="open"' open udp 19132
in_c ufw status | grep -q '19132/udp.*ALLOW.*# Hearthkeep' || die "rule not found: $(in_c ufw status)"
want "ufw: opened past an earlier deny" '.state=="open"' open tcp 25565
want "ufw: closed again" '.state=="blocked"' close tcp 25565
want "ufw: closed" '.state=="blocked"' close udp 19132
want "ufw: someone else's rule stays" '.state=="open"' close tcp 2000
in_c ufw status | grep -q '^2000/tcp.*ALLOW' || die "removed a rule it did not add"
if in_c ufw status | grep -q Hearthkeep; then die "left a rule: $(in_c ufw status)"; fi
in_c ufw status | grep -q '^22/tcp.*ALLOW' || die "SSH rule lost"
want "ufw: Docker's ports pass" '.state=="open"' check tcp 9600 false
want "the panel's port is refused" '.error|contains("belongs to the panel")' open tcp 8420
want "SSH is refused" '.error|contains("1024")' open tcp 22

in_c ufw --force disable >/dev/null
docker exec -i "$name" nft -f - <<'E'
flush ruleset
table inet filter {
  chain input {
    type filter hook input priority 0; policy drop;
    ct state established,related accept
    iif lo accept
    tcp dport { 22, 25565 } accept
  }
}
E
want "nftables: open" '.state=="open"' check tcp 25565
want "nftables: blocked, with the command" '.state=="blocked" and .firewall=="nftables" and (.canOpen|not) and .command=="nft insert rule inet filter input udp dport 19132 accept"' check udp 19132
in_c runuser -u nobody -- curl -s --unix-socket /run/hearthkeep/helper.sock http://h/v1/update >/dev/null 2>&1 && die "anyone can talk to the helper"
ok "only the panel can ask"
echo "all good on $base"
