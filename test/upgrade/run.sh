#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Updates a machine with a real older version, a running Minecraft server,
# accounts and changed settings, and compares everything before and after.
# Usage: run.sh BASE_IMAGE OLD_DEB NEW_DEB
# HK_HOOK may name a script to run in the machine first (for a proxy, say).
set -euo pipefail
base="$1" old="$(realpath "$2")" new="$(realpath "$3")"
here="$(cd "$(dirname "$0")" && pwd)"
img="hk-gate-$(basename "$base" | tr -c 'a-z0-9\n' '-')"
m="hk-upgrade-$(basename "$base" | tr -c 'a-z0-9\n' '-')"
# shellcheck disable=SC2086
docker build -q ${BUILD_ARGS:-} --build-arg BASE="$base" -t "$img" "$here/../gate" >/dev/null
docker rm -fv "$m" >/dev/null 2>&1 || true
work="$(mktemp -d)"
finish() {
  code=$?
  [ $code -eq 0 ] || docker exec "$m" journalctl -u 'hearthkeep*' --no-pager -n 40 -o cat | cut -c1-400 || true
  docker rm -fv "$m" >/dev/null 2>&1 || true
  rm -rf "$work"
  exit $code
}
trap finish EXIT
ok() { echo "ok: $*"; }
die() { echo "FAIL: $*" >&2; exit 1; }
in_m() { docker exec "$m" "$@"; }

docker run -d --name "$m" --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp -v /var/lib/docker \
  -v "$old:/old.deb:ro" -v "$new:/new.deb:ro" "$img" >/dev/null
for _ in $(seq 120); do
  case "$(in_m systemctl is-system-running 2>/dev/null || true)" in running|degraded) break ;; esac
  sleep 0.5
done
[ -z "${HK_HOOK:-}" ] || docker exec -i "$m" bash -e < "$HK_HOOK"
in_m dpkg -i /old.deb >/dev/null 2>&1 || die "install the old version"
wait_for() { # SECONDS DESCRIPTION COMMAND...
  local n="$1" what="$2"; shift 2
  for _ in $(seq $((n * 2))); do "$@" >/dev/null 2>&1 && return; sleep 0.5; done
  die "$what"
}
ready() { in_m curl -fsS http://127.0.0.1:8420/readyz; }
wait_for 60 "the old version does not start" ready
was="$(in_m hearthkeep version | head -1)"

call() { # call JAR METHOD PATH [BODY]
  in_m curl -sS -m 60 -b "/root/$1" -c "/root/$1" -H "X-CSRF-Token: $(in_m cat "/root/$1.csrf" 2>/dev/null || true)" \
    -H 'Content-Type: application/json' -X "$2" ${4:+-d "$4"} "http://127.0.0.1:8420/api/v1$3"
}
enter() { # enter JAR PATH BODY, and remember who we are
  local out t; out="$(call "$1" POST "$2" "$3")"; t="$(jq -r .csrfToken <<<"$out")"
  [ "$t" != null ] || die "$1 cannot sign in: $out"
  in_m sh -c "echo '$t' > /root/$1.csrf"
}
enter owner /setup "{\"token\":\"$(in_m hearthkeep setup-token)\",\"username\":\"owner\",\"password\":\"upgrade-test-password\"}"
id="$(call owner POST /instances '{"name":"Old world","templateId":"minecraft-java","acceptEula":true,"settings":{"flavor":"vanilla"}}' | jq -r '.id // .instance.id')"
state() { [ "$(call owner GET "/instances/$id" | jq -r .state)" = "$1" ]; }
wait_for 240 "the server is not installed: $(call owner GET "/instances/$id")" state stopped
call owner PUT "/instances/$id/settings" '{"values":{"motd":"Still here"}}' | jq -e '.title|not' >/dev/null || die settings
call owner POST "/instances/$id/actions/start" >/dev/null
wait_for 240 "the server does not start: $(call owner GET "/instances/$id")" state running
role="$(call owner GET /roles | jq '[.roles[]|select(any(.permissions[]; startswith("instance.")))][0].id')"
link="$(call owner POST /invites "{\"roleId\":$role,\"instanceId\":\"$id\",\"note\":\"Friend\"}")"
token="$(jq -r .token <<<"$link")"; [ "$token" != null ] || die "invite: $link"
enter friend "/invite/$token/accept" '{"username":"friend","password":"friend-test-password"}'
call owner POST /invites '{"note":"Not used yet"}' >/dev/null
call owner POST "/instances/$id/schedules" '{"name":"Nightly","cron":"0 4 * * *","action":"restart","enabled":true,"warnMinutes":5}' | jq -e .id >/dev/null || die schedule
call owner POST "/instances/$id/presets" '{"name":"My preset"}' >/dev/null
call owner POST "/instances/$id/command" '{"line":"scoreboard objectives add mark_from_before dummy"}' >/dev/null
call owner POST "/instances/$id/command" '{"line":"save-all flush"}' >/dev/null; sleep 2

everything() {
  for p in /users /invites /presets /network/join-site "/instances/$id/schedules" "/instances/$id/settings"; do
    echo "== $p"
    # What only the new version tells, and what changes by itself, does not count.
    call owner GET "$p" | jq -S 'walk(if type=="object" then del(.lastLoginAt,.lastSeenAt,.nextRunAt,.nextRun,."$schema",.checkedAt) else . end)'
  done
  echo "== the server"
  call owner GET "/instances/$id" | jq -S '{name,templateId,ports,autostart,limits,memoryMb}'
}
everything > "$work/before"
grep -q "Still here" "$work/before" || die "the settings were not saved"
grep -q '"friend"' "$work/before" || die "no friend: $link"
box="$(in_m docker ps -q --no-trunc --filter label=io.hearthkeep.instance="$id")"
# A mark made in the world itself; a new world would not have it.
world() { in_m sh -c "find /var/lib/hearthkeep/instances/$id -name 'scoreboard*.dat' -exec cat {} + | zcat | grep -a mark_from_before >/dev/null"; }
home="$(in_m sh -c "ip -4 -o addr show eth0" | sed -n 's/.*inet \([0-9.]*\).*/\1/p')"
reach() { in_m docker exec "$box" timeout 4 bash -c "</dev/tcp/$home/8420" 2>/dev/null; }
door=false
case "$was" in # 3.0 brought the fence
  *" 2."*) reach || die "with the old version, the game server should reach the panel" ;;
  *) ! reach || die "the old version should have a fence"
    door="$(call owner GET /safety/gate | jq .panelLocal)" ;;
esac
wait_for 10 "no mark in the world" world
ok "$was runs with a Minecraft server, a friend, a schedule, a preset and changed settings"

in_m dpkg -i /new.deb >/dev/null 2>&1 || die "install the new version"
wait_for 90 "the new version does not start" ready
now="$(in_m hearthkeep version | head -1)"
[ "$now" != "$was" ] || die "still $was"
everything > "$work/after"
diff <(grep '^[ =]*[=]' "$work/before") <(grep '^[ =]*[=]' "$work/after") >/dev/null || die "a list is missing"
# Every line of before is still there; new versions may tell more.
diff "$work/before" "$work/after" | grep '^<' | grep -v '[]}],\?$' | sed 's/,$//' > "$work/lost" || true
while read -r _ l; do grep -qF -- "$l" "$work/after" || die "changed by the update: $l"; done < "$work/lost"
ok "$now has the same accounts, invites, schedule, preset and settings; still signed in"
enter friend /auth/login '{"username":"friend","password":"friend-test-password"}'
call friend GET /instances | jq -e --arg id "$id" '[.instances[]|select(.id==$id)]|length==1' >/dev/null || die "the friend lost the server"
[ "$(call friend GET /safety | jq -r .status)" = 403 ] || die "the safety check is for admins"
ok "the friend signs in, sees the server, and not the safety check"
state running || die "the server is not seen as running"
[ "$(in_m docker inspect -f '{{.State.Running}} {{.RestartCount}}' "$box")" = "true 0" ] || die "the game was interrupted"
ok "the Minecraft server never stopped"
fenced() { call owner GET /safety/gate | jq -e '.fence and .firewall=="ok" and .panelLocal=='"$door"; }
wait_for 20 "the fence is not up: $(call owner GET /safety/gate)" fenced
! reach || die "the game server still reaches the panel"
in_m docker exec "$box" timeout 4 bash -c "</dev/tcp/127.0.0.1/25565" || die "the game does not answer"
call owner GET /safety/gates | jq -e '.closed==false' >/dev/null || die "the gates: $(call owner GET /safety/gates)"
call owner GET "/instances/$id/tunnel" | jq -e '.on==false and .connected==false' >/dev/null || die "the tunnel: $(call owner GET "/instances/$id/tunnel")"
[ -z "$(in_m docker ps -aq --filter label=io.hearthkeep.tunnel)" ] || die "the tunnel's program runs although nobody asked"
[ "$(call friend GET /safety/gates | jq -r .status)" = 403 ] || die "the gates are for admins"
ok "the running server is inside the fence, the panel is as open as it was, and nothing new is switched on"
call owner POST /safety/check '{"outside":false}' > "$work/check"
jq -e '.checks|length>=8' "$work/check" >/dev/null || die "safety: $(cat "$work/check")"
item() { jq -e --arg c "$1" --arg i "$2" '[.checks[]|select(.id==$c).items[]?|select(.code|test($i))]|length>0' "$work/check" >/dev/null; }
item ports '^port_server$' || die "the server's port is not listed: $(cat "$work/check")"
if [ "$(in_m stat -fc %T /sys/fs/cgroup)" = cgroup2fs ]; then # an older machine does not tell who opened a port
  ! item ports '^port_unknown$' || die "a port without a name: $(cat "$work/check")"
fi
[ -n "${HK_HOOK:-}" ] || ! item updates '^machine_(failed|unsupported|not_looked)$' || die "updates of the machine: $(cat "$work/check")"
ok "the safety check knows this machine: $(jq -r '[.checks[]|"\(.id) \(.status)"]|join(", ")' "$work/check")"

call owner POST "/instances/$id/actions/restart" >/dev/null; sleep 3
wait_for 240 "the server does not start again: $(call owner GET "/instances/$id")" state running
call owner POST "/instances/$id/command" '{"line":"save-all flush"}' >/dev/null; sleep 2
world || die "the world changed"
grep -q "motd=Still here" <<<"$(in_m sh -c "cat \$(find /var/lib/hearthkeep/instances/$id -name server.properties)")" || die "server.properties"
ok "restarted with the new version: same world, same settings"
call owner GET "/instances/$id/memory-advice" | jq -e '.advice|.state=="learning" and .kind=="java" and .fromMiB==.toMiB and .goals.days==7' >/dev/null ||
  die "memory advice: $(call owner GET "/instances/$id/memory-advice")"
call owner GET /memory/shelf | jq -e --arg id "$id" '.known and .totalBytes>0 and .roomBytes>0 and .chosen==[$id] and (.servers[]|select(.id==$id)|.running and .sizeBytes>0)' >/dev/null ||
  die "the shelf: $(call owner GET /memory/shelf)"
[ "$(call friend GET /memory/shelf | jq -r .status)" = 403 ] || die "the shelf is for admins"
ok "it is still learning what the server needs, and the shelf has the server on it"
echo "all good on $base"
