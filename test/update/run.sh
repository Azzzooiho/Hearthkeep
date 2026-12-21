#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Updates a real installation through the panel, on a Debian container with
# systemd. Usage: run.sh BASE_IMAGE RELEASES_DIR (from build.sh)
set -euo pipefail
base="$1" rel="$(cd "$2" && pwd)"
here="$(cd "$(dirname "$0")" && pwd)"
name="hk-update-$(basename "$base" | tr -c 'a-z0-9\n' '-')"
site="$(mktemp -d)"
cp -r "$rel/." "$site/"
# shellcheck disable=SC2086
docker build -q ${BUILD_ARGS:-} --build-arg BASE="$base" -t "$name" "$here" >/dev/null
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  -v "$site:/site:ro" -v "$here/../../packaging/install.sh:/install.sh:ro" "$name" >/dev/null
cleanup() {
  code=$?
  if [ $code -ne 0 ]; then
    echo "--- logs"
    docker exec "$name" journalctl -u 'hearthkeep*' --no-pager -n 60 -o short || true
    docker exec "$name" cat /var/lib/hearthkeep-helper/state.json || true
  fi
  docker rm -f "$name" >/dev/null 2>&1 || true
  rm -rf "$site"
  exit $code
}
trap cleanup EXIT
in_c() { docker exec "$name" "$@"; }
sh_c() { docker exec "$name" bash -euo pipefail -c "$1"; }
ok() { echo "ok: $*"; }
die() { echo "FAIL: $*" >&2; exit 1; }

for _ in $(seq 60); do
  case "$(in_c systemctl is-system-running 2>/dev/null || true)" in running|degraded) break ;; esac
  sleep 0.5
done

# A web server for the fake releases, made of systemd and shell only.
sh_c 'cat > /srv.sh <<"E"
#!/bin/bash
read -r _ path _; while read -r l && [ "$l" != $'"'"'\r'"'"' ]; do :; done
f="/site$path"; [ -f "$f" ] || { printf "HTTP/1.0 404 no\r\n\r\n"; exit; }
printf "HTTP/1.0 200 ok\r\nContent-Length: %s\r\n\r\n" "$(stat -c %s "$f")"; cat "$f"
E
chmod +x /srv.sh
cat > /etc/systemd/system/site.socket <<E
[Socket]
ListenStream=127.0.0.1:9000
Accept=yes
E
cat > /etc/systemd/system/site@.service <<E
[Service]
ExecStart=/srv.sh
StandardInput=socket
StandardOutput=socket
E
mkdir -p /etc/systemd/system/hearthkeep.service.d
printf "[Service]\nEnvironment=HEARTHKEEP_TEST_RELEASES=http://127.0.0.1:9000\n" > /etc/systemd/system/hearthkeep.service.d/test.conf
systemctl daemon-reload; systemctl start site.socket'

# Install 0.9.0 with an edited config, as a user would have.
in_c bash /install.sh --deb /site/dl/v0.9.0/hearthkeep_0.9.0_amd64.deb --skip-docker >/dev/null 2>&1 || die "install.sh"
sh_c 'echo "# my own note" >> /etc/hearthkeep/config.yaml'
api="http://127.0.0.1:8420/api/v1"
sh_c "curl -fsS -c /jar -H 'Content-Type: application/json' -d \"{\\\"token\\\":\\\"\$(hearthkeep setup-token)\\\",\\\"username\\\":\\\"admin\\\",\\\"password\\\":\\\"test-password-123\\\"}\" $api/setup | jq -r .csrfToken > /csrf"
post() { sh_c "curl -sS -b /jar -H \"X-CSRF-Token: \$(cat /csrf)\" -H 'Content-Type: application/json' -X POST -d '${2:-{\}}' $api/$1"; }
view() { sh_c "curl -fsS -b /jar $api/system/update" 2>/dev/null || true; }
installed() { in_c dpkg-query -W -f '${Version}' hearthkeep; }
offer() { sh_c "true"; cp "$site/repos/Azzzooiho/hearthkeep/releases/$1.json" "$site/repos/Azzzooiho/hearthkeep/releases/latest"; post system/update/check | jq -e --arg v "$1" '.latest==$v and .available and .canInstall' >/dev/null || die "offer $1: $(view)"; }
# update VERSION: press "Update now" and wait for the end; prints the phase.
update() {
  offer "$1"
  post system/update/install "{\"version\":\"$1\"}" >/dev/null
  for _ in $(seq 240); do
    v="$(view)"
    p="$(jq -r --arg v "$1" 'if .progress.to==$v then .progress.phase else "" end' <<<"$v" 2>/dev/null || true)"
    case "$p" in done|rolled-back|failed) echo "$p"; return ;; esac
    sleep 0.5
  done
  echo timeout
}

in_c runuser -u hearthkeep -- test ! -r /var/lib/hearthkeep-helper || die "the panel's user can read the helper's folder"
in_c runuser -u nobody -- curl -s --unix-socket /run/hearthkeep/helper.sock http://h/v1/update >/dev/null 2>&1 && die "anyone can talk to the helper"
ok "only the panel can talk to the helper"

[ "$(update 0.9.3)" = failed ] && [ "$(installed)" = 0.9.0 ] || die "changed package: $(view)"
ok "changed package refused: $(view | jq -r .progress.error)"
[ "$(update 0.9.4)" = failed ] && [ "$(installed)" = 0.9.0 ] || die "unsigned: $(view)"
ok "unsigned release refused: $(view | jq -r .progress.error)"

# Ask the helper directly, as a hijacked panel could.
sh_c 'install -d -o hearthkeep /var/lib/hearthkeep/updates; cp -r /site/dl/v0.9.3 /var/lib/hearthkeep/updates/0.9.3; chown -R hearthkeep /var/lib/hearthkeep/updates'
direct() { in_c runuser -u hearthkeep -- curl -sS --unix-socket /run/hearthkeep/helper.sock -d "$1" http://h/v1/update; }
direct '{"version":"0.9.3"}' | grep -q "does not match" || die "helper accepted a changed package"
direct '{"version":"../../tmp"}' | grep -q "not a version" || die "helper accepted a path"
direct '{"version":"0.8.0"}' | grep -q "not newer" || die "helper accepted a downgrade"
sh_c 'rm -rf /var/lib/hearthkeep/updates'
ok "the helper itself refuses bad requests"

[ "$(update 0.9.1)" = "done" ] && [ "$(installed)" = 0.9.1 ] || die "good update: $(view)"
[ "$(view | jq -r .current)" = 0.9.1 ] || die "still signed in to 0.9.1? $(view)"
sh_c 'grep -q "my own note" /etc/hearthkeep/config.yaml' || die "config.yaml was replaced"
ok "updated to 0.9.1, still signed in, config kept"

before="$(view | jq -c '[.auto,.beta]')"
[ "$(update 0.9.2)" = rolled-back ] && [ "$(installed)" = 0.9.1 ] || die "broken update: $(view)"
v="$(view)"
[ "$(jq -r .current <<<"$v")" = 0.9.1 ] && [ "$(jq -c '[.auto,.beta]' <<<"$v")" = "$before" ] || die "after rollback: $v"
jq -e '.progress.log | contains("broken on purpose")' <<<"$v" >/dev/null || die "no log: $v"
ok "broken 0.9.2 rolled back, database restored, still signed in"
echo "    $(jq -r .progress.error <<<"$v")"

for _ in $(seq 20); do
  log="$(sh_c "curl -fsS -b /jar $api/audit" | jq -r '[.entries[].action]|join(" ")')"
  [[ "$log" == *system.update_rolled_back* && "$log" == *system.update_done* ]] && break
  sleep 1
done
[[ "$log" == *system.update_rolled_back* && "$log" == *system.update_done* ]] || die "activity log: $log"
ok "activity log has both results"

# Power cut in the middle of an update.
sh_c 'systemctl stop hearthkeep; mkdir -p /var/lib/hearthkeep-helper/db; cp /var/lib/hearthkeep/db/* /var/lib/hearthkeep-helper/db/
  echo garbage > /var/lib/hearthkeep/db/hearthkeep.db; rm -f /var/lib/hearthkeep/db/*-wal
  echo "{\"phase\":\"installing\",\"from\":\"0.9.1\",\"to\":\"0.9.2\",\"startedAt\":\"2026-01-01T00:00:00Z\"}" > /var/lib/hearthkeep-helper/state.json
  systemctl is-enabled -q hearthkeep-update.service; systemctl start hearthkeep-update.service'
[ "$(view | jq -r '.progress.phase + .current')" = rolled-back0.9.1 ] || die "power cut: $(view)"
ok "recovers from a power cut"

in_c apt-get purge -y -qq hearthkeep >/dev/null 2>&1
in_c test ! -e /var/lib/hearthkeep-helper -a -d /var/lib/hearthkeep || die "purge"
ok "purge removes the helper's files and keeps the game data"
echo "PASS on $base"
