# Configuration

Hearthkeep reads `/etc/hearthkeep/config.yaml`. Restart after editing:

```bash
sudo systemctl restart hearthkeep
```

Unknown keys are rejected at startup, so a typo shows up in `journalctl -u hearthkeep`
instead of being silently ignored.

| Key | Default | Meaning |
|---|---|---|
| `data_dir` | `/var/lib/hearthkeep` | Database, game instances, backups, Steam cache. |
| `secret_key_file` | `/etc/hearthkeep/secret.key` | 32-byte key that encrypts stored secrets. Mode must be 0600. |
| `http.listen` | `0.0.0.0:8420` | Address and port of the web panel. |
| `http.interface` | *(unset)* | Bind to the first IPv4 address of this interface (e.g. `eth0`, `tailscale0`) using the port from `http.listen`. |
| `http.trusted_proxies` | `[]` | IPs/CIDRs of reverse proxies whose `X-Forwarded-*` headers are trusted. |
| `http.public_url` | *(unset)* | URL people use to reach the panel, e.g. `https://panel.example.com`. An `https://` URL marks cookies `Secure`. |
| `tls.mode` | `none` | `none`, `self-signed` or `acme` (ACME arrives in a later release). |
| `tls.domains` / `tls.email` | | For `acme`. |
| `log.format` | `json` | `json` or `text`. |
| `log.level` | `info` | `debug`, `info`, `warn`, `error`. |
| `docker.host` | *(DOCKER_HOST or default socket)* | Docker Engine address. |
| `templates.user_dir` | `<data_dir>/templates` | Your own game templates. |

## Files and permissions

| Path | Owner | Mode | Contents |
|---|---|---|---|
| `/etc/hearthkeep/config.yaml` | root:hearthkeep | 0640 | Configuration (a dpkg conffile: your edits survive upgrades) |
| `/etc/hearthkeep/secret.key` | hearthkeep | 0600 | Master key for secrets at rest |
| `/var/lib/hearthkeep/db/` | hearthkeep | 0700 | SQLite database |
| `/var/lib/hearthkeep/instances/` | hearthkeep | 0750 | One directory per game server |
| `/var/lib/hearthkeep/backups/` | hearthkeep | 0750 | Backup archives |
| `/var/lib/hearthkeep/setup-token` | hearthkeep | 0600 | One-time first-run token (deleted after setup) |

## Health endpoints

- `GET /healthz`: the process is up (always 200).
- `GET /readyz`: database and node agent work (503 otherwise). Docker's state is reported in
  the body but does not make the panel unready, so the UI can still explain the problem.
