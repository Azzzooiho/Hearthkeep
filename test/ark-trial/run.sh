#!/usr/bin/env bash
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; root="$here/../.."
sec() { echo; echo "=================== $* ($(date -u +%T))"; }
sudo rm -rf /usr/local/lib/android /usr/share/dotnet /opt/ghc /usr/local/.ghcup /opt/hostedtoolcache/CodeQL
df -h / /mnt | cat; free -m
D="$HOME/ark"; mkdir -p "$D" "$HOME/steam"
docker build -q -t steamcmd "$root/images/steamcmd"
u="$(id -u):$(id -g)"
sec download
for i in 1 2 3; do
  docker run --rm --user "$u" --security-opt seccomp=unconfined -v "$HOME/steam:/steam" -v "$D:/data" steamcmd \
    +force_install_dir /data +login anonymous +app_update 376030 validate +quit | tail -5 | tee /tmp/dl
  grep -q "Success" /tmp/dl && break
done
sec files
du -sh "$D"; ls "$D" "$D/ShooterGame" "$D/ShooterGame/Binaries/Linux" "$D/Engine/Binaries/Linux" "$D/Engine/Binaries/ThirdParty" "$D/Engine/Binaries/ThirdParty/SteamCMD" 2>&1
find "$D/ShooterGame/Content" -name "*.umap" -size +200k | sed "s|$D/||" | grep -E "/(TheIsland|TheCenter|ScorchedEarth_P|Ragnarok|Aberration_P|Extinction|Valguero_P|Genesis|CrystalIsles|Gen2|LostIsland|Fjordur|Aquatica|PGARK)\.umap"
ls "$D/ShooterGame/Content/Maps" "$D/ShooterGame/Content/Mods" 2>&1 | head -60
docker run --rm -v "$D:/data:ro" debian:bookworm-slim ldd /data/ShooterGame/Binaries/Linux/ShooterGameServer
C="$D/ShooterGame/Saved/Config/LinuxServer"; mkdir -p "$C"
ini() { cat > "$C/GameUserSettings.ini" <<I
[ServerSettings]
RCONEnabled=True
RCONPort=27020
ServerAdminPassword=trialpass
ServerPassword=secret
DifficultyOffset=1.0
XPMultiplier=2.0
serverPVE=True
$1

[SessionSettings]
SessionName=Hearthkeep trial server

[/Script/Engine.GameSession]
MaxPlayers=17
I
}
start() { # name, extra docker options in O, image in I, args
  docker rm -f ark >/dev/null 2>&1
  docker run -d --name ark --user "$u" --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges:true ${O:-} \
    -e HOME=/data -v "$D:/data" -w /data/ShooterGame/Binaries/Linux -p 7777-7778:7777-7778/udp -p 27015:27015/udp -p 27020:27020 "${I:-debian:bookworm-slim}" "$@" >/dev/null
  t0=$(date +%s)
}
wait_up() { # seconds
  for i in $(seq "$1"); do
    [ "$(docker inspect -f '{{.State.Running}}' ark)" = true ] || { echo "STOPPED after $(( $(date +%s) - t0 ))s exit $(docker inspect -f '{{.State.ExitCode}}' ark)"; return 1; }
    if (( i % 15 == 0 )); then echo "$(( $(date +%s) - t0 ))s $(docker stats --no-stream --format '{{.MemUsage}} {{.CPUPerc}}' ark) log=$(wc -l < "$D/ShooterGame/Saved/Logs/ShooterGame.log" 2>/dev/null)"; fi
    if python3 "$here/ask.py" rcon listplayers >/tmp/r 2>&1; then echo "RCON UP after $(( $(date +%s) - t0 ))s"; cat /tmp/r; return 0; fi
    sleep 1
  done; echo "NOT UP"; return 1
}
show() { sec "docker logs ($1)"; docker logs -t ark 2>&1 | tail -60; sec "ShooterGame.log ($1)"; cat "$D/ShooterGame/Saved/Logs/ShooterGame.log" 2>&1 | cut -c1-300 | head -120; }

sec "run 1: plain, max players from the ini"
ini ""
start ./ShooterGameServer "TheIsland?listen?Port=7777?QueryPort=27015" -server -log
wait_up 900
sleep 20; python3 "$here/ask.py" query
python3 "$here/ask.py" rcon listplayers "ServerChat hello there" "broadcast hi" SaveWorld "KickPlayer 76561197960287930" "BanPlayer 76561197960287930" "UnbanPlayer 76561197960287930" nonsense GetGameLog
docker stats --no-stream ark; docker exec ark sh -c 'ulimit -n; cat /proc/1/limits | grep -i "open files"'
sudo ss -ulnp | grep -E "777|2701" ; docker exec ark cat /proc/net/udp
sec "DoExit"; t=$(date +%s); python3 "$here/ask.py" rcon DoExit; timeout 120 docker wait ark; echo "stopped after $(( $(date +%s) - t ))s"
show 1; sec "ini after"; cat "$C/GameUserSettings.ini" | head -80; ls -la "$C" "$D/ShooterGame/Saved" "$D/ShooterGame/Saved/SavedArks" "$D/ShooterGame/Saved/Logs"
ls -la "$D" | head -40; ls "$D/ShooterGame/Binaries/Linux"

sec "run 2: stdout, max players in the start line, SIGINT"
start ./ShooterGameServer "TheIsland?listen?Port=7777?QueryPort=27015?MaxPlayers=23" -server -log -stdout -servergamelog -NoBattlEye -clusterid=abc -ClusterDirOverride=/data/cl -NoTransferFromFiltering
wait_up 600; sleep 10; python3 "$here/ask.py" query; python3 "$here/ask.py" rcon "ServerChat hello" GetGameLog
t=$(date +%s); docker kill -s INT ark >/dev/null; timeout 90 docker wait ark; echo "SIGINT stopped after $(( $(date +%s) - t ))s"
show 2

mods() {
  cat > "$C/Game.ini" <<I
[ModInstaller]
ModIDS=1404697612
I
  ini "ActiveMods=1404697612"
  start ./ShooterGameServer "TheIsland?listen?Port=7777?QueryPort=27015?MaxPlayers=23" -server -log -automanagedmods
  wait_up 600; show "$1"; find "$D/ShooterGame/Content/Mods" -maxdepth 1 | tail -5; find "$D/Engine/Binaries/ThirdParty/SteamCMD" -maxdepth 3 | head -20
  docker rm -f ark >/dev/null
}
mkdir -p "$D/Engine/Binaries/ThirdParty/SteamCMD/Linux"; docker run --rm --user "$u" --entrypoint sh -v "$D:/data" steamcmd -c 'cp -a /opt/steamcmd/. /data/Engine/Binaries/ThirdParty/SteamCMD/Linux/'
sec "run 3: mod, Docker's own seccomp"; I=steamcmd O="--entrypoint=" mods 3
if ! ls "$D/ShooterGame/Content/Mods/1404697612.mod"; then
  sec "run 4: mod, socketcall allowed"; I=steamcmd O="--entrypoint= --security-opt seccomp=$root/internal/agent/seccomp_steamcmd.json" mods 4
  ls -la "$D/ShooterGame/Content/Mods/" | head
fi
sec "the panel downloading a mod itself"
docker run --rm --user "$u" --security-opt seccomp=unconfined -v "$HOME/steam:/steam" steamcmd +login anonymous +workshop_download_item 346110 1404697612 +quit | tail -4
find "$HOME/steam" -path "*workshop/content*" | head -40
exit 0
