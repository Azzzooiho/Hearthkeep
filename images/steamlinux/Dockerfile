# SPDX-License-Identifier: AGPL-3.0-or-later
# Debian with the libraries that native Linux game servers from Steam load.
# The game itself is on the data volume (see installer: steamcmd). Built on
# the host by Hearthkeep the first time a server needs it.
#
# Sources (checked 2026-12-22):
# - Valheim: libsdl2, libcurl4, ca-certificates, libpulse and libatomic1 are
#   what lloesche/valheim-server-docker (commit 0ab6cdc) installs. Which of
#   them Valheim really needs is UNVERIFIED.
# - Palworld: ldd on PalServer-Linux-Shipping 1.1.1 lists glibc only; HTTPS
#   needs ca-certificates.
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates libatomic1 libcurl4 libpulse0 libsdl2-2.0-0 libstdc++6 \
 && rm -rf /var/lib/apt/lists/*
