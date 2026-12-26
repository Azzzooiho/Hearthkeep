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

sec "A: settings written before the first start"
ini; start ./ShooterGameServer "TheIsland$U" -server -log; up; find "$D/ShooterGame/Saved/Config" | head -30
docker kill -s INT ark; timeout 60 docker wait ark; echo "log after stop: $(stat -c %s "$L")"
sec "B: the same settings, second start, with -servergamelog"
ini; start ./ShooterGameServer "TheIsland$U" -server -log -servergamelog; up
docker kill ark >/dev/null
sec "C: RCON in the start line, the rest in the file, -stdout"
ini; start ./ShooterGameServer "TheIsland$U?RCONEnabled=True?RCONPort=27020" -server -log -stdout; up
docker kill ark >/dev/null
sec "D: all in the start line, both log options"
start ./ShooterGameServer "TheIsland$U?RCONEnabled=True?RCONPort=27020?ServerAdminPassword=trialpass?ServerPassword=secret?SessionName=Trial" -server -log -stdout -servergamelog; up
python3 "$here/ask.py" rcon listplayers "ServerChat hello there" "broadcast hi" SaveWorld "KickPlayer 76561197960287930" "BanPlayer 76561197960287930" "UnbanPlayer 76561197960287930" nonsense GetGameLog 2>&1 | cut -c1-300
docker stats --no-stream ark
t=$(date +%s); python3 "$here/ask.py" rcon DoExit 2>&1 | tail -2; timeout 100 docker wait ark; echo "DoExit stopped after $(( $(date +%s) - t ))s"
docker logs ark 2>&1 | tail -20; cat "$L" | cut -c1-260 | head -60
sec "ini after DoExit"; grep -nE "^\[|RCON|Password|SessionName|XPMult|MaxPlayers" "$C/GameUserSettings.ini"; ls -la "$D/ShooterGame/Saved/SavedArks"
sec "E: settings written after a clean stop"
ini; start ./ShooterGameServer "TheIsland$U" -server -log -servergamelog; up
docker kill ark >/dev/null
sec "F: mod, with the download folder where ARK looks"
B="$D/Engine/Binaries/ThirdParty/SteamCMD/Linux"; mkdir -p "$B" "$D/Steam/steamapps"
docker run --rm --user "$u" --entrypoint sh -v "$D:/data" steamcmd -c 'cp -a /opt/steamcmd/. /data/Engine/Binaries/ThirdParty/SteamCMD/Linux/'
ln -sfn /data/Steam/steamapps "$B/steamapps"
printf '[ModInstaller]\nModIDS=1404697612\n' > "$C/Game.ini"; ini "ActiveMods=1404697612"
I=steamcmd O="--entrypoint= --security-opt seccomp=$root/internal/agent/seccomp_steamcmd.json" start ./ShooterGameServer "TheIsland$U?RCONEnabled=True" -server -log -servergamelog -automanagedmods
up 300; ls "$D/ShooterGame/Content/Mods"; docker logs ark 2>&1 | grep -v "update\|package" | tail -15; cut -c1-260 "$L" | head -40
exit 0
