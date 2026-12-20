# SPDX-License-Identifier: AGPL-3.0-or-later
# GE-Proton, for Windows-only servers such as ARK: Survival Ascended.
# Built on the host by Hearthkeep when first needed.
#
# Sources (checked December 2026):
# - GE-Proton releases: https://github.com/GloriousEggroll/proton-ge-custom/releases
# - Version, SHA-512 and the libraries ARK needs (python3 for the proton
#   script, freetype): mschnitzer/ark-survival-ascended-linux-container-image
#   (root/usr/share/proton/GE-Proton10-17.sha512sum, appliance.kiwi,
#   root/usr/bin/start_server, commit 3c7a5850, August 2026).
#   That image ran on openSUSE; the Debian package names are our own
#   mapping (python3, libfreetype6, lib32gcc-s1).
#
# The prefix lives in the server's folder (STEAM_COMPAT_DATA_PATH), created
# by proton on the first start, because the root file system is read-only.
# A machine ID silences a warning from Proton (the community image above
# writes one too).
FROM debian:bookworm-slim
ARG PROTON=GE-Proton10-17
ARG PROTON_SHA512=d21bd48479ab35213a7bf5b7eb87d0f156da16891cdc6bed3665e268811304c20cc9834ff901b9d4e31abc6d10bf6b8066276d32f7c487607270a3a9f975ae2c
RUN dpkg --add-architecture i386 \
 && apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl python3 libfreetype6 lib32gcc-s1 \
 && rm -rf /var/lib/apt/lists/* \
 && curl -fsSL -o /tmp/proton.tar.gz "https://github.com/GloriousEggroll/proton-ge-custom/releases/download/${PROTON}/${PROTON}.tar.gz" \
 && echo "${PROTON_SHA512}  /tmp/proton.tar.gz" | sha512sum -c - \
 && mkdir -p /opt/proton \
 && tar -xzf /tmp/proton.tar.gz -C /opt/proton --strip-components=1 \
 && rm /tmp/proton.tar.gz \
 && cat /proc/sys/kernel/random/uuid | tr -d - > /etc/machine-id
COPY proton-run /usr/local/bin/proton-run
ENV HOME=/data XDG_RUNTIME_DIR=/tmp \
    STEAM_COMPAT_CLIENT_INSTALL_PATH=/data/.steam \
    STEAM_COMPAT_DATA_PATH=/data/.proton
ENTRYPOINT ["/usr/local/bin/proton-run"]
