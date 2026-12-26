#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Turns on compressed memory with the package's command on a Debian container
# with systemd. The kernel is the machine's own, so it needs zram, and a
# machine without zram swap. Usage: run.sh BASE_IMAGE PACKAGE.deb
set -euo pipefail
base="$1" deb="$(realpath "$2")"
here="$(cd "$(dirname "$0")" && pwd)"
name="hk-zram-$(basename "$base" | tr -c 'a-z0-9\n' '-')"
ok() { echo "ok: $*"; }
die() { echo "FAIL: $*" >&2; exit 1; }
if grep -q /dev/zram /proc/swaps; then die "this machine already has compressed memory"; fi
# shellcheck disable=SC2086
docker build -q ${BUILD_ARGS:-} --build-arg BASE="$base" -t "$name" "$here" >/dev/null
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  -v "$deb:/hearthkeep.deb:ro" "$name" >/dev/null
in_c() { docker exec "$name" "$@"; }
cleanup() {
  code=$?
  if [ $code -ne 0 ]; then
    in_c journalctl --no-pager -n 40 -o short || true
    cat /proc/swaps
  fi
  # The device belongs to the kernel and would outlive the container.
  in_c hearthkeep compressed-memory --stop >/dev/null 2>&1 || true
  docker rm -f "$name" >/dev/null 2>&1 || true
  exit $code
}
trap cleanup EXIT
for _ in $(seq 60); do
  case "$(in_c systemctl is-system-running 2>/dev/null || true)" in running | degraded) break ;; esac
  sleep 1
done
in_c apt-get install -y -qq /hearthkeep.deb >/dev/null 2>&1 || in_c dpkg -i --force-depends /hearthkeep.deb >/dev/null

# On a real machine /dev shows new devices by itself; a container's does not.
major="$(awk '$2 == "zram" { print $1 }' /proc/devices)"
[ -n "$major" ] || die "this machine's kernel has no zram"
for i in $(seq 0 7); do in_c sh -c "[ -e /dev/zram$i ] || mknod -m 600 /dev/zram$i b $major $i"; done

in_c systemctl is-enabled hearthkeep-zram.service >/dev/null 2>&1 && die "on without being asked"
grep -q /dev/zram /proc/swaps && die "on without being asked"
in_c hearthkeep compressed-memory
grep -q /dev/zram /proc/swaps || die "no compressed memory"
in_c systemctl is-active --quiet hearthkeep-zram.service || die "the service is not active"
ok "on after one command"
in_c hearthkeep compressed-memory >/dev/null
[ "$(grep -c /dev/zram /proc/swaps)" = 1 ] || die "a second time made another one"

pid="$(in_c systemctl show -p MainPID --value hearthkeep)"
if [ "$pid" != 0 ]; then
  in_c nsenter -t "$pid" -m sh -c 'grep -q /dev/zram /proc/swaps && cat /sys/block/$(grep -o "zram[0-9]*" /proc/swaps)/mm_stat' >/dev/null ||
    die "the panel's service cannot read it"
  ok "the panel's service can read it"
fi

in_c systemctl stop hearthkeep-zram.service
grep -q /dev/zram /proc/swaps && die "still on after the service stopped"
in_c systemctl start hearthkeep-zram.service
grep -q /dev/zram /proc/swaps || die "the service does not turn it on, as after a restart"
ok "the service turns it on by itself"

# A game that holds 450 MB with a limit of 300 MB. The memory compresses to
# about a third.
hold='x = [bytes([i % 251]) * 3000 + __import__("os").urandom(1096) for i in range(450 * 256)]; print(sum(b[0] for b in x) > 0)'
hold() { docker run --rm --memory 300m --memory-swap "$1" python:3-slim python -c "$hold"; }
docker pull -q python:3-slim >/dev/null
if hold 300m; then die "450 MB fit into 300 MB without compression"; fi
[ "$(hold 600m)" = True ] || die "450 MB do not fit with compression"
ok "a container holds more than its limit, and only when it may"

# The panel's switch, as the panel's user.
ask() { in_c runuser -u hearthkeep -- curl -sS --unix-socket /run/hearthkeep/helper.sock "$@" http://h/v1/compressed-memory; }
want() { case "$2" in *"$3"*) ok "$1" ;; *) die "$1: $2" ;; esac; }
want "the helper sees it" "$(ask)" '{"on":true,"ours":true}'
want "the switch turns it off" "$(ask -d '{"on":false}')" '"on":false'
grep -q /dev/zram /proc/swaps && die "still on after the switch"
in_c systemctl is-enabled hearthkeep-zram.service >/dev/null 2>&1 && die "still enabled after the switch"
want "nothing else can be asked" "$(ask -d '{"on":true,"size":1}')" 'malformed'
want "the switch turns it on" "$(ask -d '{"on":true}')" '{"on":true,"ours":true}'
in_c systemctl is-enabled --quiet hearthkeep-zram.service || die "off after a restart"
in_c runuser -u nobody -- curl -s --unix-socket /run/hearthkeep/helper.sock http://h/v1/compressed-memory >/dev/null 2>&1 && die "anyone can ask the helper"
ok "only the panel can ask"

in_c hearthkeep compressed-memory --remove
grep -q /dev/zram /proc/swaps && die "still on after --remove"
in_c systemctl is-enabled hearthkeep-zram.service >/dev/null 2>&1 && die "still enabled after --remove"
ok "off again"
echo PASS
