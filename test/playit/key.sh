#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Makes a playit.gg key for the "Real playit.gg tunnel" test, the same way
# Hearthkeep's own Connect button does. playit.gg's page for Docker gives keys
# that may carry tunnels but not make them. You approve it on playit.gg, and
# the key is only shown here: nothing is saved or sent anywhere else.
set -euo pipefail

api="${PLAYIT_API:-https://api.playit.gg}"

ask() { # path, json
  curl -sS -m 20 -X POST -H 'Content-Type: application/json' -H 'User-Agent: Hearthkeep' -d "$2" "$api$1"
}

# At most 20 characters, or playit.gg's page refuses it.
code="$(od -An -N10 -tx1 /dev/urandom | tr -d ' \n')"
setup="{\"code\":\"$code\",\"agent_type\":\"self-managed\",\"version\":\"Hearthkeep test\"}"

echo
echo "Open this link, sign in to playit.gg and approve:"
echo
echo "  https://playit.gg/claim/$code"
echo
echo "Waiting for you. Leave this window open, or press Ctrl+C to stop."

for _ in $(seq 400); do
  answer="$(ask /claim/setup "$setup" || true)"
  case "$answer" in
    *UserAccepted*)
      key="$(ask /claim/exchange "{\"code\":\"$code\"}" | grep -oE '"secret_key" *: *"[0-9A-Za-z]+"' | grep -oE '[0-9A-Za-z]{16,}' | tail -1 || true)"
      if [ -n "$key" ]; then
        echo
        echo "Approved. This is the key. Copy only this line, and show it to nobody:"
        echo
        echo "$key"
        echo
        exit 0
      fi
      ;;
    *UserRejected*) echo "You refused it on playit.gg. Run this again to start over." >&2; exit 1 ;;
    *CodeExpired*) echo "The link is too old. Run this again to get a new one." >&2; exit 1 ;;
    *WaitingForUser*) ;;
    *) echo "playit.gg did not answer as expected, trying again: ${answer:0:200}" >&2 ;;
  esac
  sleep 3
done
echo "Nobody approved it. Run this again to get a new link." >&2
exit 1
