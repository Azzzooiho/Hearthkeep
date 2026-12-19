# SPDX-License-Identifier: AGPL-3.0-or-later
# Wine with a virtual display, for Windows-only servers such as Assetto
# Corsa Competizione. Built on the host by Hearthkeep when first needed.
#
# Sources (checked December 2026):
# - Debian 12 ships Wine 8.0 (packages wine and wine64); a 64-bit server
#   needs no i386 packages.
# - ACC under Wine: fattylewis/assetto_corsa_competizione_server runs
#   accServer.exe with plain Wine (WINEARCH=win64, WINEDEBUG=-all).
#   UNVERIFIED: that Debian's Wine 8.0 runs the current accServer.exe; the
#   community image used Ubuntu's wine-development.
# - Xvfb gives Windows programs that expect a display one to talk to;
#   xvfb-run starts it for the length of the command.
#
# The Wine prefix lives in the server's folder (WINEPREFIX=/data/.wine) and
# is created on the first start, because the root file system is read-only.
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends wine wine64 xvfb xauth ca-certificates \
 && rm -rf /var/lib/apt/lists/* \
 && cat /proc/sys/kernel/random/uuid | tr -d - > /etc/machine-id
COPY wine-run /usr/local/bin/wine-run
ENV HOME=/data WINEPREFIX=/data/.wine WINEARCH=win64 WINEDEBUG=-all XDG_RUNTIME_DIR=/tmp
ENTRYPOINT ["/usr/local/bin/wine-run"]
