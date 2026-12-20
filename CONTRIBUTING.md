# Contributing to Hearthkeep

Thanks for helping. This guide covers the basics.

## Development setup

Requirements: Go 1.26+, Node.js 22+, Docker Engine 24+, `make`. Run `make tools` once to install buf, the protobuf generators and nfpm.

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
