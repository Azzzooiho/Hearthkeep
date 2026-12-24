#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Prepares, unplugs and plugs in a real (virtual) disk on a Debian container
# with systemd and udev. Usage: run.sh BASE_IMAGE PACKAGE.deb
set -euo pipefail
base="$1" deb="$(realpath "$2")"
here="$(cd "$(dirname "$0")" && pwd)"
name="hk-disk-$(basename "$base" | tr -c 'a-z0-9\n' '-')"
# shellcheck disable=SC2086
docker build -q ${BUILD_ARGS:-} --build-arg BASE="$base" -t "$name" "$here" >/dev/null
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --name "$name" --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  -v "$deb:/hearthkeep.deb:ro" -v "$here/../../packaging/install.sh:/install.sh:ro" "$name" >/dev/null
cleanup() {
  code=$?
  if [ $code -ne 0 ]; then
    echo "--- logs"
    docker exec "$name" journalctl --no-pager -n 60 -o short || true
  fi
  # The virtual disk belongs to the kernel and would outlive the container.
  docker exec "$name" bash -c 'systemctl stop mnt-hearthkeep.mount; losetup -d "$(cat /loop)"' >/dev/null 2>&1 || true
  docker rm -f "$name" >/dev/null 2>&1 || true
  exit $code
}
trap cleanup EXIT
in_c() { docker exec "$name" "$@"; }
sh_c() { docker exec -i "$name" bash -euo pipefail -c "$1"; }
ok() { echo "ok: $*"; }
die() { echo "FAIL: $*" >&2; exit 1; }

booted() {
  for _ in $(seq 60); do
    case "$(in_c systemctl is-system-running 2>/dev/null || true)" in running|degraded) return ;; esac
    sleep 0.5
  done
}
booted
# As on a real machine; containers start with private mounts.
in_c mount --make-rshared /
in_c systemctl daemon-reexec

# Virtual disks are of the type "loop". This shows ours, and only ours, as
# a disk: the machine running this test has disks of its own.
sh_c 'cat > /usr/local/bin/lsblk <<"E"
#!/bin/bash
/usr/bin/lsblk "$@" | jq --arg d "$(cat /loop)" ".blockdevices |= map(select(.path==\$d) | .type=\"disk\")"
E
chmod +x /usr/local/bin/lsblk
truncate -s 3G /disk.img; echo none > /loop
cat > /plug <<"E"
#!/bin/bash
set -e
d="$(losetup -f)"; [ -e "$d" ] || mknod "$d" b 7 "${d#/dev/loop}"
losetup "$d" /disk.img; echo "$d" > /loop; udevadm settle
E
chmod +x /plug'

in_c bash /install.sh --deb /hearthkeep.deb --skip-docker >/dev/null 2>&1 || die "install.sh"
api="http://127.0.0.1:8420/api/v1"
sh_c "curl -fsS -c /jar -H 'Content-Type: application/json' -d \"{\\\"token\\\":\\\"\$(hearthkeep setup-token)\\\",\\\"username\\\":\\\"admin\\\",\\\"password\\\":\\\"test-password-123\\\"}\" $api/setup | jq -r .csrfToken > /csrf"
state() {
  sh_c "curl -sS -b /jar -H \"X-CSRF-Token: \$(cat /csrf)\" -X POST $api/backup-disk/check" |
    jq -r '"\(.state) \(.enabled) \(.problem // "fine")"'
}
expect() {
  for _ in $(seq 20); do
    got="$(state)"
    [ "$got" = "$1" ] && return
    sleep 0.5
  done
  die "$2: the panel says '$got', not '$1'"
}
pid() { in_c systemctl show -p MainPID --value hearthkeep; }

expect "absent false fine" "without a disk"
sh_c '! hearthkeep backup-disk </dev/null' >/dev/null 2>&1 || die "no disk, but it went on"
in_c /plug
# Something precious on the disk.
sh_c 'mkfs.ext4 -q -F -L photos "$(cat /loop)"; udevadm settle; blkid -p "$(cat /loop)" > /before'
sh_c 'printf "1\nyes\n" | hearthkeep backup-disk > /out 2>&1 && exit 1; grep -q "photos" /out' || die "went on without the word"
sh_c 'blkid -p "$(cat /loop)" | cmp - /before' || die "the disk was changed without the word"
ok "nothing is erased without the exact word"

before="$(pid)"
sh_c 'printf "1\nerase %s\n" "$(basename "$(cat /loop)")" | hearthkeep backup-disk' || die "prepare the disk"
expect "ready true fine" "after preparing the disk"
[ "$(pid)" = "$before" ] || die "the panel was restarted"
[ "$(in_c stat -c '%U %a' /mnt/hearthkeep/copies)" = "hearthkeep 750" ] || die "owner of the copies"
in_c runuser -u hearthkeep -- touch /mnt/hearthkeep/copies/mine
if in_c runuser -u hearthkeep -- touch /mnt/hearthkeep/x 2>/dev/null; then die "the panel can write outside its folder"; fi
sh_c 'cp /bin/true /mnt/hearthkeep/copies/run; ! /mnt/hearthkeep/copies/run 2>/dev/null' || die "programs on the disk can be run"
ok "a prepared disk is used at once, without restarting the panel"

sh_c 'systemctl stop mnt-hearthkeep.mount; losetup -d "$(cat /loop)"; udevadm settle'
# The panel waits a while before it calls the disk missing.
expect "absent true fine" "after unplugging"
if in_c runuser -u hearthkeep -- mkdir /mnt/hearthkeep/copies 2>/dev/null; then die "the panel can write where the disk was"; fi
in_c /plug
expect "ready true fine" "after plugging it in again"
in_c test -f /mnt/hearthkeep/copies/mine || die "the files are gone"
ok "unplugging is noticed, and the disk comes back by itself"

in_c hearthkeep backup-disk --remove >/dev/null
expect "absent true fine" "after --remove"
sh_c 'printf "1\n" | hearthkeep backup-disk > /out; grep -q "stay as they are" /out' || die "connect a prepared disk"
expect "ready true fine" "after connecting a prepared disk"
in_c test -f /mnt/hearthkeep/copies/mine || die "a prepared disk was erased"
ok "a disk with backups is connected without erasing it"

sh_c 'systemctl stop mnt-hearthkeep.mount; losetup -d "$(cat /loop)"'
docker restart -t 20 "$name" >/dev/null
booted
in_c systemctl is-active --quiet hearthkeep || die "the panel does not start without the disk"
ok "the machine and the panel start without the disk"
