#!/usr/bin/env bash
# Second trial: how do settings get in, what writes the log, how does it stop?
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; root="$here/../.."
sec() { echo; echo "=================== $* ($(date -u +%T))"; }
sudo rm -rf /usr/local/lib/android /usr/share/dotnet /opt/ghc /usr/local/.ghcup /opt/hostedtoolcache/CodeQL
D="$HOME/ark"; mkdir -p "$D" "$HOME/steam"
docker build -q -t steamcmd "$root/images/steamcmd"
u="$(id -u):$(id -g)"
sec download
for i in 1 2 3; do
  docker run --rm --user "$u" --security-opt seccomp=unconfined -v "$HOME/steam:/steam" -v "$D:/data" steamcmd \
    +force_install_dir /data +login anonymous +app_update 376030 +quit | tail -3 | tee /tmp/dl
  grep -q "Success" /tmp/dl && break
done
C="$D/ShooterGame/Saved/Config/LinuxServer"; L="$D/ShooterGame/Saved/Logs/ShooterGame.log"
ini() { mkdir -p "$C"; cat > "$C/GameUserSettings.ini" <<I
[ServerSettings]
RCONEnabled=True
RCONPort=27020
ServerAdminPassword=trialpass
ServerPassword=secret
XPMultiplier=2.0
${1:-}
[SessionSettings]
SessionName=Hearthkeep trial server
I
}
start() {
  docker rm -f ark >/dev/null 2>&1; rm -f "$L"
  docker run -d --name ark --user "$u" --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges:true ${O:-} \
    -e HOME=/data -v "$D:/data" -w /data/ShooterGame/Binaries/Linux -p 7777-7778:7777-7778/udp -p 27015:27015/udp -p 27020:27020 "${I:-debian:bookworm-slim}" "$@" >/dev/null
  t0=$(date +%s)
}
up() { # waits for Steam's query, then says whether the settings were used
  while (( $(date +%s) - t0 < ${1:-200} )); do
    [ "$(docker inspect -f '{{.State.Running}}' ark)" = true ] || { echo "STOPPED exit $(docker inspect -f '{{.State.ExitCode}}' ark)"; break; }
    python3 "$here/ask.py" query > /tmp/q 2>/dev/null && { echo "QUERY after $(( $(date +%s) - t0 ))s"; break; }; sleep 3
  done
  sleep 12; python3 "$here/ask.py" query 2>&1 | tail -1
  timeout 60 python3 "$here/ask.py" rcon listplayers 2>&1 | tail -2
  echo "log bytes: $(stat -c %s "$L" 2>/dev/null)"; grep -nE "^\[|RCONE|AdminPass|SessionName|XPMult" "$C/GameUserSettings.ini" | head -20
}
U="?listen?Port=7777?QueryPort=27015?MaxPlayers=23"

T="$root/templates/ark-survival-evolved/template.yaml"
sec "which log can be read while the game runs?"
start stdbuf -oL ./ShooterGameServer "TheIsland$U" -server -log -stdout -FORCELOGFLUSH; up
docker logs ark 2>&1 | cut -c1-200 | tail -20; echo "---- file"; cut -c1-200 "$L" | head -20
if docker logs ark 2>&1 | grep -q "Full Startup"; then echo "CHOICE stdout"; run="stdbuf -oL" opt="-stdout"
elif grep -q "Full Startup" "$L"; then echo "CHOICE file"; opt="-FORCELOGFLUSH"
  run="sh -c 'log=/data/ShooterGame/Saved/Logs/ShooterGame.log; mkdir -p \"\${log%/*}\"; : > \"\$log\"; tail -n 0 -F \"\$log\" \& exec \"\$@\"' ark"
else echo "CHOICE none"; docker rm -f ark; exit 1; fi
docker rm -f ark >/dev/null; rm -rf "$D"
sed -i "s|@RUN@|$run|; s|@LOGOPT@|$opt|" "$T"; grep -n -A6 "^start:" "$T"
sec "the real panel"
make -C "$root" test-e2e-ark 2>&1 | grep -v "level=DEBUG" | cut -c1-400 | tail -150
