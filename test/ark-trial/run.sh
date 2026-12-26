#!/usr/bin/env bash
# The real panel with the real game.
set -uo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
sudo rm -rf /usr/local/lib/android /usr/share/dotnet /opt/ghc /usr/local/.ghcup /opt/hostedtoolcache/CodeQL
make -C "$root" test-e2e-ark 2>&1 | grep -v "level=DEBUG\|applied migration" | cut -c1-900 | tail -150
exit "${PIPESTATUS[0]}"
