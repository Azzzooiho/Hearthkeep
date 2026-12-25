#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Builds fake releases of the container image into $1, signed with a
# throwaway key, and pushes the images to the registry $2 (localhost:5000):
#   0.9.0  the starting point
#   0.9.1  a good update
#   0.9.2  a broken update: it damages the database and does not start
#   0.9.3  a release whose image file was changed after signing
#   0.9.4  a release that names the image of another version
# Needs web/dist, the crop plugin and minisign.
set -euo pipefail
out="$(mkdir -p "$1" && cd "$1" && pwd)" repo="$2/test/hearthkeep"
cd "$(dirname "$0")/../.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
minisign -G -W -p "$work/key.pub" -s "$work/key" >/dev/null
key="$(sed -n 2p "$work/key.pub")"
api="$out/repos/Azzzooiho/hearthkeep/releases"
mkdir -p "$api"

for v in 0.9.0 0.9.1 0.9.2 0.9.3 0.9.4; do
  dir="$out/dl/v$v" file="hearthkeep_${v}_image.txt"
  mkdir -p "$dir"
  case "$v" in
    0.9.[01]) make -s build VERSION="$v" TEST_SIGNING_KEY="$key" ;;
    0.9.2)
      cat > bin/hearthkeep <<'X'
#!/bin/sh
setpriv --reuid 1000 --regid 1000 --clear-groups sh -c 'echo broken > /var/lib/hearthkeep/db/hearthkeep.db'
echo "this version is broken on purpose"
exit 1
X
      ;;
  esac
  if [[ "$v" == 0.9.[012] ]]; then
    chmod 755 bin/hearthkeep
    make -s image VERSION="$v" IMAGE="$repo:$v" >/dev/null 2>&1
    docker push -q "$repo:$v" >/dev/null
    docker inspect -f '{{index .RepoDigests 0}}' "$repo:$v" > "$dir/$file"
  else
    cp "$out/dl/v0.9.1/hearthkeep_0.9.1_image.txt" "$dir/$file"
  fi
  (cd "$dir" && sha256sum "$file" > checksums.txt)
  minisign -S -s "$work/key" -m "$dir/checksums.txt" -t "hearthkeep $v" >/dev/null
  printf '{"tag_name":"v%s","html_url":"https://github.com/x","body":"Notes for %s"}' "$v" "$v" > "$api/$v.json"
done
tr a-f b-fa < "$out/dl/v0.9.1/hearthkeep_0.9.1_image.txt" > "$out/dl/v0.9.3/hearthkeep_0.9.3_image.txt"
rm -f bin/hearthkeep bin/hearthkeep-helper
echo "releases ready in $out"
