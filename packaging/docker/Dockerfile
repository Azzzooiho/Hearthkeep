# SPDX-License-Identifier: AGPL-3.0-or-later
# The panel as a container image. Built by "make image" and the release
# workflow from an already built bin/hearthkeep; see docs/docker.md.
FROM debian:13-slim

RUN apt-get update -qq \
  && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends ca-certificates tzdata nftables >/dev/null \
  && rm -rf /var/lib/apt/lists/* \
  && mkdir -p /var/lib/hearthkeep /etc/hearthkeep

COPY bin/hearthkeep /usr/bin/hearthkeep
COPY packaging/config.yaml /usr/share/hearthkeep/config.yaml
RUN sed -i '1s/sudo systemctl restart hearthkeep/docker compose restart/' /usr/share/hearthkeep/config.yaml

# It starts as root, only to hand new folders to the panel's user and to
# join the Docker socket's group, and then runs as that user
# (internal/container/enter.go).
ENV HEARTHKEEP_CONTAINER=1
ENTRYPOINT ["/usr/bin/hearthkeep"]
CMD ["serve"]
HEALTHCHECK --interval=30s --timeout=10s --start-period=60s CMD ["/usr/bin/hearthkeep", "healthcheck"]

ARG VERSION=dev
LABEL org.opencontainers.image.title="hearthkeep" \
  org.opencontainers.image.description="Self-hosted game server panel" \
  org.opencontainers.image.source="https://github.com/Azzzooiho/hearthkeep" \
  org.opencontainers.image.licenses="AGPL-3.0-or-later" \
  org.opencontainers.image.version="${VERSION}"
