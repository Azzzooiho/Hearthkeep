# SPDX-License-Identifier: AGPL-3.0-or-later
# SteamCMD, for downloading game servers from Steam. Built on the host by
# Hearthkeep the first time a server needs it.
#
# Sources (checked December 2026):
# - Valve's Linux download and its 32-bit library needs:
#   https://developer.valvesoftware.com/wiki/SteamCMD#Linux
#   (lib32gcc-s1; the tarball from steamcdn-a.akamaihd.net). Valve publishes
#   no checksum; the download is over HTTPS and SteamCMD updates itself.
# - The same URL is used by mschnitzer/ark-survival-ascended-linux-container-image
#   (root/usr/bin/start_server).
#
# SteamCMD updates itself into its own folder, so the image keeps a pristine
# copy in /opt/steamcmd and steamcmd-run copies it to /steam (a folder the
# panel keeps per Steam account, which also holds the cached login) the
# first time. The container runs as the panel's user with a read-only root.
FROM debian:bookworm-slim
RUN dpkg --add-architecture i386 \
 && apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl lib32gcc-s1 lib32stdc++6 tini \
 && rm -rf /var/lib/apt/lists/* \
 && mkdir -p /opt/steamcmd \
 && curl -fsSL https://steamcdn-a.akamaihd.net/client/installer/steamcmd_linux.tar.gz | tar -xz -C /opt/steamcmd
COPY steamcmd-run /usr/local/bin/steamcmd-run
ENV HOME=/steam
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/steamcmd-run"]
