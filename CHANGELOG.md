# Changelog

All notable changes to this project are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the
project uses [Semantic Versioning](https://semver.org/). Entries are generated from
[Conventional Commits](https://www.conventionalcommits.org/) at release time.

## [Unreleased]

### Added
- Project skeleton: Go controller and node agent in one binary, SQLite with migrations,
  first-run setup wizard protected by a one-time setup token, argon2id password hashing,
  server-side sessions, CSRF protection, login rate limiting, OpenAPI-documented REST API,
  host checks (Docker, cgroup v2, Proxmox LXC detection), React web UI shell,
  Debian package with a sandboxed systemd unit, and an install script that sets up Docker CE.
- `hearthkeep` CLI: `serve`, `setup-token`, `reset-password`, `uninstall [--delete-game-data]`,
  `openapi`, `version`.
