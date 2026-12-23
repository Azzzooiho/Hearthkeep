# Contributing to Hearthkeep

Thanks for helping. This guide covers the basics.

## Development setup

Requirements: Go 1.26+, Node.js 22+, Docker Engine 24+, `make`; for the crop growth plugin and the package also Java 21 and Maven. Run `make tools` once to install buf, the protobuf generators and nfpm.

```bash
make deps      # Go modules + web/ npm install
make web       # build the React UI into web/dist (embedded into the binary)
make build     # build ./bin/hearthkeep
make dev       # run the panel against ./dev-data on http://127.0.0.1:8420
make test      # Go + web unit tests
make lint      # golangci-lint + eslint + tsc
```

For UI work, run `make dev` in one terminal and `npm --prefix web run dev` in another. Vite
proxies `/api` to the Go server.

`make generate` regenerates the Connect/protobuf code (`proto/`) and the TypeScript API types
from the OpenAPI spec. Commit the generated files.

## Project layout

| Path | What |
|---|---|
| `cmd/hearthkeep` | CLI entry point (`serve`, `setup-token`, `uninstall`, `version`) |
| `internal/controller` | Web UI, REST API, auth, database, scheduler |
| `internal/agent` | Node agent: Docker, files, metrics, SFTP (talks to the controller only through `proto/agent/v1`) |
| `proto/` | Agent RPC definitions (Connect) |
| `templates/` | Built-in game templates |
| `images/` | Runtime container images, published to GHCR |
| `web/` | React + TypeScript UI |
| `packaging/` | `.deb`, systemd unit, install script |
| `docs/` | User and developer docs, including `decisions.md` |

**The agent boundary is strict.** Controller code must not import `internal/agent/...` directly,
except for the wiring in `internal/app`. It goes through the generated Connect client, so the
agent can later run on another machine.

## Commits and pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org/): `feat(templates): add Purpur resolver`,
  `fix(auth): ...`, `docs: ...`, `chore(ci): ...`. The changelog is generated from these.
- Keep commits small and logical. Add tests for behaviour changes.
- Record significant technical decisions in `docs/decisions.md`.
- New source files carry the SPDX header `// SPDX-License-Identifier: AGPL-3.0-or-later`.

## Game facts

Templates must cite their sources (app IDs, ports, flags, file paths) in comments. If you can't
verify a fact, mark it `# UNVERIFIED:` and say so in the pull request rather than guessing.

## Security issues

Please do not open public issues for vulnerabilities. Use GitHub's private vulnerability
reporting on this repository instead.

## Making a release

1. In `CHANGELOG.md`, rename `## [Unreleased]` to `## [X.Y.Z] - YYYY-MM-DD` and add a fresh
   empty `## [Unreleased]` above it. Merge that to `main`.
2. On GitHub, open **Actions → Release → Run workflow**, keep the branch on `main`, type the
   version (`X.Y.Z`) and click **Run workflow**. It tests, builds the `.deb` and binary, creates
   the `vX.Y.Z` tag and publishes the release with that changelog section as its notes.
   Pushing a `vX.Y.Z` tag does the same.

The workflow signs `checksums.txt`; panels refuse a release without a valid signature. It needs a
[minisign](https://jedisct1.github.io/minisign/) key, made once:

```bash
minisign -G -W -p hearthkeep.pub -s hearthkeep.key
```

- Put the whole content of `hearthkeep.key` in the repository secret `MINISIGN_SECRET_KEY`
  (**Settings → Secrets and variables → Actions**) and keep a copy somewhere safe and offline.
  Never commit it or send it to anyone.
- Put `hearthkeep.pub` in `internal/release/signing.pub`, and its second line in `SIGNING_KEYS` in
  `packaging/install.sh` (a test checks that they match).

To replace the key without breaking anyone's updates:

1. Make a new key. Add its public key **below** the old one in `signing.pub`, and after it in
   `SIGNING_KEYS`. Publish a release, still signed with the old key: panels learn the new one from it.
2. Put the new secret key in `MINISIGN_SECRET_KEY` and remove the old public key from both files. The next
   release is signed with the new key, and panels that install it stop trusting the old one.

A panel that skipped the release from step 1 has to run the install command once by hand.

To try the whole update on a Debian container (good, broken, changed and unsigned releases):

```bash
make web plugin && test/update/build.sh /tmp/releases && test/update/run.sh debian:13 /tmp/releases
```
