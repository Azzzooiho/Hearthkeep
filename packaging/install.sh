#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Hearthkeep installer for Debian 12 (bookworm) and 13 (trixie), x86_64.
#
#   curl -fsSL https://raw.githubusercontent.com/azzzooiho/hearthkeep/main/packaging/install.sh | sudo bash
#
# It installs Docker CE from Docker's official apt repository if Docker is
# missing, installs the latest Hearthkeep .deb from GitHub Releases (verifying
# its signature and SHA-256 checksum), enables the systemd service and prints the panel URL
# and the one-time setup token.
#
# Running it again updates Hearthkeep to the latest release. Game servers
# keep running during the update, and settings and game data are kept.
#
# Options (pass after "bash -s --" when piping):
#   --deb FILE        install this local .deb instead of downloading one
#   --version X.Y.Z   install a specific release instead of the latest
#   --skip-docker     do not install Docker (you manage it yourself)
#   --force           continue on an untested OS, or reinstall the same version
set -euo pipefail

REPO="azzzooiho/hearthkeep"
# Releases are signed with one of these minisign keys (the keys in
# internal/release/signing.pub, separated by spaces; a test keeps them equal).
SIGNING_KEYS="RWQ+Q9FjyBB+dg0mrVYh1+OxgLuGgjrKigD4oUVyTRIwC+mDnZs7h5GV"
HELPER_DIR="/var/lib/hearthkeep-helper"
DEB_FILE=""
HK_VERSION=""
SKIP_DOCKER=0
FORCE=0
WORKDIR=""
UP_TO_DATE=0

say()  { printf '\033[1;33m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;31mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

parse_args() {
  while [ $# -gt 0 ]; do
    case "$1" in
      --deb) DEB_FILE="${2:?--deb needs a file}"; shift 2 ;;
      --version) HK_VERSION="${2:?--version needs a value}"; HK_VERSION="${HK_VERSION#v}"; shift 2 ;;
      --skip-docker) SKIP_DOCKER=1; shift ;;
      --force) FORCE=1; shift ;;   # also reinstalls the same version
      -h|--help) sed -n '2,20p' "$0" 2>/dev/null || true; exit 0 ;;
      *) die "unknown option: $1" ;;
    esac
  done
}

check_system() {
  [ "$(id -u)" -eq 0 ] || die "run this script as root (use sudo)"
  [ "$(uname -m)" = "x86_64" ] || die "Hearthkeep supports x86_64 (amd64) hosts only"
  [ -r /etc/os-release ] || die "cannot read /etc/os-release"
  # Read os-release in a subshell: it defines VERSION, NAME and others that
  # would overwrite this script's own variables.
  local os_info
  # shellcheck disable=SC1091
  os_info="$(. /etc/os-release; printf '%s\n%s\n%s\n%s' "${ID:-}" "${VERSION_ID:-}" "${VERSION_CODENAME:-}" "${PRETTY_NAME:-this OS}")"
  OS_ID="$(sed -n 1p <<<"$os_info")"
  OS_VERSION="$(sed -n 2p <<<"$os_info")"
  OS_CODENAME="$(sed -n 3p <<<"$os_info")"
  OS_NAME="$(sed -n 4p <<<"$os_info")"
  if [ "$OS_ID" != "debian" ] || { [ "$OS_VERSION" != "12" ] && [ "$OS_VERSION" != "13" ]; }; then
    if [ "$FORCE" -eq 1 ]; then
      warn "$OS_NAME is not tested; continuing because of --force"
    else
      die "$OS_NAME is not supported (Debian 12 or 13 required). Use --force to try anyway."
    fi
  fi
  command -v systemctl >/dev/null || die "systemd is required"

  local virt=""
  if command -v systemd-detect-virt >/dev/null; then
    virt="$(systemd-detect-virt --container 2>/dev/null || true)"
  fi
  if [ "$virt" = "lxc" ]; then
    warn "This machine is an LXC container. Docker inside LXC needs nesting enabled on the Proxmox host:"
    warn "  Proxmox UI: container -> Options -> Features -> nesting (and keyctl for unprivileged containers)."
    warn "A Proxmox VM is the recommended host for Hearthkeep."
  fi
}

apt_install() {
  DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "$@"
}

install_docker() {
  if command -v docker >/dev/null && docker info >/dev/null 2>&1; then
    say "Docker is already installed ($(docker version --format '{{.Server.Version}}' 2>/dev/null || echo unknown))"
    return
  fi
  if [ "$SKIP_DOCKER" -eq 1 ]; then
    warn "Docker is not running and --skip-docker was given; the panel will report Docker as unreachable."
    return
  fi
  say "Installing Docker CE from Docker's official apt repository"
  apt-get update -qq
  apt_install ca-certificates curl
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/debian/gpg -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/debian ${OS_CODENAME} stable" \
    > /etc/apt/sources.list.d/docker.list
  apt-get update -qq
  apt_install docker-ce docker-ce-cli containerd.io
  systemctl enable --now docker.service
  docker info >/dev/null 2>&1 || die "Docker was installed but is not running: check 'systemctl status docker'"
}

download_deb() {
  if [ -n "$DEB_FILE" ]; then
    [ -f "$DEB_FILE" ] || die "no such file: $DEB_FILE"
    DEB_FILE="$(readlink -f "$DEB_FILE")"
    return
  fi
  apt-get update -qq
  apt_install ca-certificates curl >/dev/null
  local api="https://api.github.com/repos/${REPO}/releases/latest"
  if [ -n "$HK_VERSION" ]; then
    api="https://api.github.com/repos/${REPO}/releases/tags/v${HK_VERSION}"
  fi
  say "Looking up the Hearthkeep release"
  local json
  json="$(curl -fsSL -H 'Accept: application/vnd.github+json' "$api")" || die "could not reach GitHub releases ($api)"
  local deb_url sums_url
  deb_url="$(printf '%s' "$json" | grep -o '"browser_download_url": *"[^"]*_amd64\.deb"' | head -n1 | sed 's/.*"\(https[^"]*\)"/\1/')"
  sums_url="$(printf '%s' "$json" | grep -o '"browser_download_url": *"[^"]*checksums\.txt"' | head -n1 | sed 's/.*"\(https[^"]*\)"/\1/')"
  [ -n "$deb_url" ] || die "the release has no amd64 .deb asset"
  local tag installed
  tag="$(printf '%s' "$json" | grep -o '"tag_name": *"[^"]*"' | head -n1 | sed 's/.*"v\{0,1\}\([^"]*\)"$/\1/')"
  installed="$(dpkg-query -W -f='${Version}' hearthkeep 2>/dev/null || true)"
  installed="${installed/\~/-}"
  if [ -n "$installed" ] && [ "$installed" = "$tag" ] && [ "$FORCE" -eq 0 ]; then
    say "Hearthkeep $installed is already installed and up to date"
    UP_TO_DATE=1
    return
  fi
  if [ -n "$installed" ]; then
    say "Updating Hearthkeep from $installed to $tag"
  fi
  [ -n "$sums_url" ] || die "the release has no checksums.txt; refusing to install an unverified package"

  WORKDIR="$(mktemp -d)"
  trap 'rm -rf "$WORKDIR"' EXIT
  local dir="$WORKDIR"
  DEB_FILE="$dir/$(basename "$deb_url")"
  say "Downloading $(basename "$deb_url")"
  curl -fsSL -o "$DEB_FILE" "$deb_url"
  curl -fsSL -o "$dir/checksums.txt" "$sums_url"
  local want got
  want="$(grep " $(basename "$deb_url")\$" "$dir/checksums.txt" | awk '{print $1}')"
  got="$(sha256sum "$DEB_FILE" | awk '{print $1}')"
  [ -n "$want" ] && [ "$want" = "$got" ] || die "checksum mismatch for $(basename "$deb_url")"
  say "Checksum verified"
  verify_signature "$tag" "$dir/checksums.txt" "$sums_url.minisig"
}

# verify_signature VERSION CHECKSUMS SIGNATURE_URL: checks that the checksums
# were signed by the project, for exactly this version.
verify_signature() {
  if [ "$1" = "0.1.0" ] || [ -z "$SIGNING_KEYS" ]; then
    warn "version $1 was published before releases were signed; only its checksum was checked"
    return
  fi
  apt_install minisign >/dev/null
  curl -fsSL -o "$2.minisig" "$3" || die "version $1 is not signed; refusing to install it"
  local key comment=""
  for key in $SIGNING_KEYS; do
    if comment="$(minisign -V -Q -P "$key" -m "$2" -x "$2.minisig" 2>/dev/null)"; then break; fi
    comment=""
  done
  [ -n "$comment" ] || die "the signature of version $1 is not valid; refusing to install it"
  [ "$comment" = "hearthkeep $1" ] || die "the signature belongs to '$comment', not to version $1; refusing to install it"
  say "Signature verified"
}

install_panel() {
  say "Installing the hearthkeep package"
  apt-get update -qq || true
  # Keep an edited config.yaml without asking: a question would read its
  # answer from this script when it is piped into bash.
  DEBIAN_FRONTEND=noninteractive apt-get install -y \
    -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold "$DEB_FILE" </dev/null
  # Kept so that "Update now" in the panel can go back to this version.
  install -d -m 0700 "$HELPER_DIR"
  install -m 0600 "$DEB_FILE" "$HELPER_DIR/installed.deb"
  # postinst adds the user to the docker group if Docker was already there;
  # make sure of it in case Docker was installed afterwards.
  if getent group docker >/dev/null && ! id -nG hearthkeep | grep -qw docker; then
    usermod -aG docker hearthkeep
    systemctl restart hearthkeep.service
  fi
}

print_summary() {
  say "Waiting for the panel to start"
  local i port scheme=http
  if grep -Eq '^ *mode: *(self-signed|acme)' /etc/hearthkeep/config.yaml 2>/dev/null; then scheme=https; fi
  port="$(sed -n 's/^ *listen: *[^:]*:\([0-9]*\).*/\1/p' /etc/hearthkeep/config.yaml | head -n1)"
  port="${port:-8420}"
  # Probe the port with bash's /dev/tcp so this works without curl.
  for i in $(seq 1 30); do
    if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then break; fi
    sleep 1
  done
  if ! systemctl is-active --quiet hearthkeep.service; then
    die "the hearthkeep service did not start: check 'journalctl -u hearthkeep -n 50'"
  fi
  echo
  say "Hearthkeep is running."
  echo "  Open one of these addresses in your browser:"
  local ip
  for ip in $(hostname -I 2>/dev/null); do
    case "$ip" in *:*) continue ;; esac
    echo "    ${scheme}://${ip}:${port}"
  done
  echo
  if [ -s /var/lib/hearthkeep/setup-token ]; then
    echo "  First-run setup token (you will be asked for it):"
    echo
    echo "    $(cat /var/lib/hearthkeep/setup-token)"
    echo
    echo "  Show it again later with: sudo hearthkeep setup-token"
  else
    echo "  Setup was already completed; sign in with your existing account."
  fi
  echo
  echo "  Not at home, but on a rented machine, and the page does not open? Then run: sudo hearthkeep open-panel"
  echo "  Game server ports must be forwarded on your router (the panel lists them per server)."
  echo "  Exposing the panel to the internet? Read the security notes first:"
  echo "    https://github.com/${REPO}#security-notes"
}

main() {
  parse_args "$@"
  check_system
  install_docker
  download_deb
  [ "$UP_TO_DATE" -eq 1 ] || install_panel
  print_summary
}

# Tests source this file with HK_INSTALL_SOURCED=1 to call single functions.
[ "${HK_INSTALL_SOURCED:-}" = 1 ] || main "$@"
