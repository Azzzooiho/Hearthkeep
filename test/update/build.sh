#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Builds fake releases signed with a throwaway key into $1:
#   0.9.0  the starting point
#   0.9.1  a good update
#   0.9.2  a broken update: it damages the database and does not start
#   0.9.3  a good update whose package was changed after signing
#   0.9.4  a good update without a signature
# Needs web/dist, the crop plugin, nfpm and minisign.
set -euo pipefail
out="$(mkdir -p "$1" && cd "$1" && pwd)"
cd "$(dirname "$0")/../.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
minisign -G -W -p "$work/key.pub" -s "$work/key" >/dev/null
key="$(sed -n 2p "$work/key.pub")"
repo="$out/repos/Azzzooiho/hearthkeep/releases"
mkdir -p "$repo"

for v in 0.9.0 0.9.1 0.9.2 0.9.3 0.9.4; do
  rm -f bin/hearthkeep
  make -s build VERSION="$v" TEST_SIGNING_KEY="$key"
  if [ "$v" = 0.9.2 ]; then
    printf '#!/bin/sh\necho broken > /var/lib/hearthkeep/db/hearthkeep.db\necho "this version is broken on purpose"\nexit 1\n' > bin/hearthkeep
  fi
  make -s deb VERSION="$v" DEB_VERSION="$v" >/dev/null
  dir="$out/dl/v$v"
  mkdir -p "$dir"
  mv "dist/hearthkeep_${v}_amd64.deb" "$dir/"
  (cd "$dir" && sha256sum hearthkeep_* > checksums.txt)
  minisign -S -s "$work/key" -m "$dir/checksums.txt" -t "hearthkeep $v" >/dev/null
  printf '{"tag_name":"v%s","html_url":"https://github.com/x","body":"Notes for %s"}' "$v" "$v" > "$repo/$v.json"
done
echo x >> "$out/dl/v0.9.3/hearthkeep_0.9.3_amd64.deb"
rm "$out/dl/v0.9.4/checksums.txt.minisig"
rm -f bin/hearthkeep bin/hearthkeep-helper
echo "releases ready in $out"
