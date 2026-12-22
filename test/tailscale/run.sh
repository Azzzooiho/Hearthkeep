#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Installs the real Tailscale through the helper, on a Debian container with
# systemd, and asks for a sign-in page. Nothing is signed in.
# SKIP_SIGN_IN=1 leaves out the sign-in page, which needs Tailscale's servers.
# APT_PROXY and APT_CA are for networks with a proxy.
# Usage: run.sh BASE_IMAGE HEARTHKEEP_DEB
set -euo pipefail
base="$1" deb="$(realpath "$2")"
here="$(cd "$(dirname "$0")" && pwd)"
name="hk-tailscale-$(basename "$base" | tr -c 'a-z0-9\n' '-')"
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

if [ -n "${APT_PROXY:-}" ]; then
  docker cp -q "$APT_CA" "$name:/etc/proxy-ca.crt"
  printf 'Acquire::https::Proxy "%s";\nAcquire::http::Proxy "%s";\nAcquire::https::CAInfo "/etc/proxy-ca.crt";\n' "$APT_PROXY" "$APT_PROXY" |
    docker exec -i "$name" sh -c 'cat >/etc/apt/apt.conf.d/99proxy'
fi

# As the panel's user, like the panel itself.
ask() { in_c runuser -u hearthkeep -- curl -sS --unix-socket /run/hearthkeep/helper.sock "$@" http://h/v1/tailscale; }
state() { in_c runuser -u hearthkeep -- curl -sS --unix-socket /run/tailscale/tailscaled.sock "http://local-tailscaled.sock/localapi/v0/status?peers=false"; }
want() { # want DESCRIPTION JQ_TEST OUTPUT
  jq -e "$2" <<<"$3" >/dev/null || die "$1: $3"
  ok "$1"
}

want "nothing installed yet" '.installing|not' "$(ask)"
want "sign-in needs an installation" '.error|contains("not installed")' "$(ask -d '{"action":"sign-in"}')"
want "other actions are refused" '.error|contains("unknown")' "$(ask -d '{"action":"up --ssh"}')"
in_c runuser -u nobody -- curl -s --unix-socket /run/hearthkeep/helper.sock http://h/v1/tailscale >/dev/null 2>&1 && die "anyone can talk to the helper"
ok "only the panel can ask"

want "installing" '.installing' "$(ask -d '{"action":"install"}')"
want "one at a time" '.error|contains("right now")' "$(ask -d '{"action":"install"}')"
for _ in $(seq 180); do
  out="$(ask)"
  jq -e .installing <<<"$out" >/dev/null || break
  sleep 1
done
want "installed" '(.installing|not) and (.error|not)' "$out"
in_c systemctl is-active -q tailscaled || die "tailscaled is not running"
in_c systemctl is-enabled -q tailscaled || die "tailscaled does not start with the machine"
in_c dpkg -s tailscale | grep '^Version'
in_c dpkg -V tailscale-archive-keyring || die "the built-in key is not the package's"
ok "the built-in key is the one of Tailscale's own package"
in_c apt-get update -qq || die "the package sources are broken"
for _ in $(seq 20); do
  out="$(state)"
  jq -e '.BackendState=="NeedsLogin"' <<<"$out" >/dev/null && break
  sleep 0.5
done
want "the panel can read that it is signed out" '.BackendState=="NeedsLogin"' "$out"

if [ -z "${SKIP_SIGN_IN:-}" ]; then
  want "sign-in" '.error|not' "$(ask -d '{"action":"sign-in"}')"
  want "a page to sign in" '.AuthURL|startswith("https://login.tailscale.com/")' "$(state)"
fi
want "sign-out" '.error|not' "$(ask -d '{"action":"sign-out"}')"
echo "all good on $base"
