#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Runs the panel with the published compose.yaml, creates and starts a real
# Minecraft server in it, and updates it through the panel.
# Usage: run.sh RELEASES_DIR REGISTRY (as given to build.sh)
# It uses the names "hearthkeep" and port 8420 on this machine.
# HK_OVERRIDE may name one more compose file (for a proxy, say).
set -euo pipefail
rel="$(cd "$1" && pwd)" repo="$2/test/hearthkeep"
here="$(cd "$(dirname "$0")" && pwd)"
dir="$(mktemp -d)" pub="$(mktemp -d)"
cp -r "$rel/." "$pub/"
cd "$dir"
sed "s#image: .*#image: $repo:latest#" "$here/../../packaging/docker/compose.yaml" > compose.yaml
cat > compose.override.yaml <<E2
services:
  hearthkeep:
    environment:
      HEARTHKEEP_TEST_RELEASES: http://127.0.0.1:9000
      MY_OWN: "kept"
E2
export COMPOSE_FILE="compose.yaml:compose.override.yaml${HK_OVERRIDE:+:$HK_OVERRIDE}"
python3 -m http.server -b 127.0.0.1 -d "$pub" 9000 >/dev/null 2>&1 &
web=$!
cleanup() {
  code=$?
  if [ $code -ne 0 ]; then
    echo "--- logs"
    docker ps -a
    for c in hearthkeep hearthkeep-old hearthkeep-updater; do echo "- $c"; docker logs -n 25 "$c" 2>&1 | cut -c1-400 || true; done
    docker run --rm -v "$dir:/d" debian:13-slim cat /d/data/updater/state.json || true
  fi
  docker rm -f hearthkeep-updater hearthkeep-old >/dev/null 2>&1 || true
  docker compose exec -T hearthkeep hearthkeep uninstall --yes >/dev/null 2>&1 || true
  docker compose down >/dev/null 2>&1 || true
  kill $web
  docker run --rm -v "$dir:/d" debian:13-slim sh -c 'rm -rf /d/*' || true
  rm -rf "$dir" "$pub"
  exit $code
}
trap cleanup EXIT
ok() { echo "ok: $*"; }
die() { echo "FAIL: $*" >&2; exit 1; }
api="http://127.0.0.1:8420/api/v1"
get() { curl -fsS -b jar "$api/$1"; }
send() { curl -sS -b jar -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' -X "$1" -d "${3:-{\}}" "$api/$2"; }
view() { get system/update 2>/dev/null || true; }
wait_for() { # SECONDS DESCRIPTION COMMAND...
  local n="$1" what="$2"; shift 2
  for _ in $(seq $((n * 2))); do "$@" >/dev/null 2>&1 && return; sleep 0.5; done
  die "$what"
}
ready() { curl -fsS http://127.0.0.1:8420/readyz; }

# A mistake that would lose every world has to stop the start.
docker tag "$repo:0.9.0" "$repo:latest"
out="$(docker run --rm --network host --tmpfs /var/lib/hearthkeep --tmpfs /etc/hearthkeep -v /var/run/docker.sock:/var/run/docker.sock "$repo:latest" 2>&1 || true)"
[[ "$out" == *"has to list it under volumes"* ]] || die "started without a data folder: $out"
out="$(docker run --rm -v "$dir/x:/var/lib/hearthkeep" -v "$dir/y:/etc/hearthkeep" -v /var/run/docker.sock:/var/run/docker.sock "$repo:latest" 2>&1 || true)"
[[ "$out" == *"network_mode: host"* ]] || die "started without host networking: $out"
ok "mistakes in compose.yaml are refused with an explanation"

docker compose up -d 2>/dev/null
wait_for 60 "the panel did not start" ready
token="$(docker compose exec -T hearthkeep hearthkeep setup-token)"
csrf="$(curl -fsS -c jar -H 'Content-Type: application/json' -d "{\"token\":\"$token\",\"username\":\"admin\",\"password\":\"test-password-123\"}" "$api/setup" | jq -r .csrfToken)"
[ "$(docker compose exec -T hearthkeep hearthkeep healthcheck && echo yes)" = yes ] || die healthcheck
pid="$(docker inspect -f '{{.State.Pid}}' hearthkeep)"
[ "$(awk '/^Uid/{print $2,$3,$4}' "/proc/$pid/status")" = "1000 1000 1000" ] || die "not running as user 1000"
[ "$(awk '/^CapEff/{print $2}' "/proc/$pid/status")" = 0000000000000400 ] || die "rights: $(grep Cap "/proc/$pid/status")"
[ "$(awk '/^NoNewPrivs/{print $2}' "/proc/$pid/status")" = 1 ] || die "new privileges allowed"
[ "$(stat -c '%u %a' config/secret.key 2>/dev/null || docker compose exec -T hearthkeep stat -c '%u %a' /etc/hearthkeep/secret.key)" = "1000 600" ] || die "secret key"
get status | jq -e '.container and (.setupRequired|not)' >/dev/null || die status
[ "$(get host | jq -r '[.warnings[].code]|map(select(.=="in_container" or .=="os_untested" or .=="docker_unreachable"))|length')" = 0 ] || die "warnings: $(get host)"
printf 'a-long-new-password\n' | docker compose exec -T hearthkeep hearthkeep reset-password admin 2>/dev/null | grep -q "docker compose restart" || die "reset-password"
csrf="$(curl -fsS -c jar -H 'Content-Type: application/json' -d '{"username":"admin","password":"a-long-new-password"}' "$api/auth/login" | jq -r .csrfToken)"
ok "runs as a normal user with one right, set up and signed in"

if [ -z "${SKIP_GAME:-}" ]; then
  made="$(send POST instances '{"name":"Docker test","templateId":"minecraft-java","acceptEula":true,"settings":{"flavor":"vanilla"}}')"
  id="$(jq -r '.id // .instance.id' <<<"$made")"
  [ "$id" != null ] || die "create: $made"
  state() { [ "$(get "instances/$id" | jq -r .state)" = "$1" ]; }
  wait_for 240 "the server was not installed: $(get "instances/$id")" state stopped
  started="$(send POST "instances/$id/actions/start")"
  wait_for 240 "the server did not start: $started" state running
  game="$(docker ps -q --filter label=io.hearthkeep.instance="$id")"
  src="$(docker inspect -f '{{range .Mounts}}{{if eq .Type "bind"}}{{.Source}} {{end}}{{end}}' "$game")"
  [[ "$src" == "$dir/data/instances/$id"* ]] || die "the game's folder is $src"
  ok "a Minecraft server runs with its world in ./data"
fi

offer() { cp "$pub/repos/Azzzooiho/hearthkeep/releases/$1.json" "$pub/repos/Azzzooiho/hearthkeep/releases/latest"; send POST system/update/check | jq -e --arg v "$1" '.latest==$v and .available and .canInstall' >/dev/null || die "offer $1: $(view)"; }
update() {
  offer "$1"
  send POST system/update/install "{\"version\":\"$1\"}" >/dev/null
  for _ in $(seq 400); do
    v="$(view)"
    p="$(jq -r --arg v "$1" 'if .progress.to==$v then .progress.phase else "" end' <<<"$v" 2>/dev/null || true)"
    case "$p" in done|rolled-back|failed) echo "$p"; return ;; esac
    sleep 0.5
  done
  echo timeout
}
label() { docker inspect -f "{{index .Config.Labels \"$1\"}}" hearthkeep; }
gone() { ! docker inspect "$1"; }

for v in 0.9.3 0.9.4; do
  [ "$(update $v)" = failed ] && [ "$(view | jq -r .current)" = 0.9.0 ] || die "$v: $(view)"
  ok "$v refused: $(view | jq -r .progress.error)"
done

# A power cut in the middle: Docker starts the updater again, which goes back.
first="$(docker inspect -f '{{.Id}}' hearthkeep)"
offer 0.9.1
send POST system/update/install '{"version":"0.9.1"}' >/dev/null
wait_for 60 "the update did not begin" docker inspect hearthkeep-old
docker restart -t 0 hearthkeep-updater >/dev/null
wait_for 60 "the updater is still there" gone hearthkeep-updater
[ "$(view | jq -r '.progress.phase + .current')" = rolled-back0.9.0 ] || die "power cut: $(view)"
[ "$(docker inspect -f '{{.Id}} {{.HostConfig.RestartPolicy.Name}}' hearthkeep)" = "$first unless-stopped" ] || die "power cut: not the old container"
ok "recovers from a power cut"

docker compose exec -T -u 1000 hearthkeep sh -c 'echo "# my own note" >> /etc/hearthkeep/config.yaml'
[ "$(update 0.9.1)" = "done" ] || die "good update: $(view)"
[ "$(view | jq -r .current)" = 0.9.1 ] || die "still signed in to 0.9.1? $(view)"
[ "$(label org.opencontainers.image.version)" = 0.9.1 ] || die "label"
[ "$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}} {{.HostConfig.ReadonlyRootfs}} {{.HostConfig.CapDrop}}' hearthkeep)" = "unless-stopped true [ALL]" ] || die "settings of the container"
docker inspect -f '{{.Config.Env}}' hearthkeep | grep -q MY_OWN=kept || die "own variable lost"
wait_for 30 "the updater is still there" gone hearthkeep-updater
gone hearthkeep-old >/dev/null 2>&1 || die "the old container is still there"
docker compose exec -T -u 1000 hearthkeep grep -q "my own note" /etc/hearthkeep/config.yaml || die "config.yaml was replaced"
ok "updated to 0.9.1, still signed in, container settings kept"
before="$(docker inspect -f '{{.Id}}' hearthkeep)"
docker compose up -d 2>/dev/null
[ "$(docker inspect -f '{{.Id}}' hearthkeep)" = "$before" ] || die "compose replaced the updated container"
ok "docker compose still knows the container and leaves it alone"
if [ -n "${game:-}" ]; then
  wait_for 30 "the server is not seen as running" state running
  [ "$(docker inspect -f '{{.State.Running}} {{.RestartCount}}' "$game")" = "true 0" ] || die "the game was interrupted"
  ok "the Minecraft server kept running during the update"
fi

[ "$(update 0.9.2)" = rolled-back ] || die "broken update: $(view)"
v="$(view)"
[ "$(jq -r .current <<<"$v")" = 0.9.1 ] || die "after going back: $v"
jq -e '.progress.log | contains("broken on purpose")' <<<"$v" >/dev/null || die "no log: $v"
wait_for 30 "the updater is still there" gone hearthkeep-updater
[ "$(docker inspect -f '{{.Id}} {{.HostConfig.RestartPolicy.Name}}' hearthkeep)" = "$before unless-stopped" ] || die "not the old container"
[ "$(docker image inspect -f '{{.Id}}' "$repo:latest")" = "$(docker inspect -f '{{.Image}}' hearthkeep)" ] || die "latest is not the version that runs"
ok "broken 0.9.2 undone, database restored, still signed in"
echo "    $(jq -r .progress.error <<<"$v")"
echo "PASS"
