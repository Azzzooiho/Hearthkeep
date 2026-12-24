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
| `tls.mode` | `none` | `none`, `self-signed` or `acme` (automatic Let's Encrypt certificates). |
| `tls.domains` | | For `acme`: the domain names people type, e.g. `[panel.example.com]`. No IP addresses or wildcards. |
| `tls.email` | | For `acme`, optional: Let's Encrypt writes here before a certificate expires if renewal keeps failing. |
| `log.format` | `json` | `json` or `text`. |
| `log.level` | `info` | `debug`, `info`, `warn`, `error`. |
| `docker.host` | *(DOCKER_HOST or default socket)* | Docker Engine address. |
| `templates.user_dir` | `<data_dir>/templates` | Your own game templates. |
| `updates.check` | `true` | Ask GitHub once a day whether a newer release exists and tell admins. `false` also stops automatic updates; admins can still check by hand on the About page. |
| `sftp.enabled` | `true` | Built-in SFTP server for game server files. |
| `sftp.listen` | `:2022` | Address and port for SFTP. Without a host it uses the web panel's address. Env: `HEARTHKEEP_SFTP_LISTEN`. |

## Files and permissions

| Path | Owner | Mode | Contents |
|---|---|---|---|
| `/etc/hearthkeep/config.yaml` | root:hearthkeep | 0640 | Configuration (a dpkg conffile: your edits survive upgrades) |
| `/etc/hearthkeep/secret.key` | hearthkeep | 0600 | Master key for secrets at rest |
| `/var/lib/hearthkeep/db/` | hearthkeep | 0700 | SQLite database |
| `/var/lib/hearthkeep/instances/` | hearthkeep | 0750 | One directory per game server |
| `/var/lib/hearthkeep/backups/` | hearthkeep | 0750 | Backup archives (each file 0600: they contain RCON passwords) |
| `/mnt/hearthkeep/copies/` | hearthkeep | 0750 | The [backup disk](backup-disk.md), when one is set up. The folder above it belongs to root |
| `/etc/systemd/system/mnt-hearthkeep.mount` | root | 0644 | Connects the backup disk; written by `hearthkeep backup-disk` |
| `/var/lib/hearthkeep/sftp/ssh_host_ed25519_key` | hearthkeep | 0600 | SFTP host key, created on first start |
| `/var/lib/hearthkeep/setup-token` | hearthkeep | 0600 | One-time first-run token (deleted after setup) |

## SFTP

The panel runs its own SFTP server, so you can move big files (worlds, mod packs) with an app
such as FileZilla, WinSCP or Cyberduck. Sign in with your panel username and password. You see
one folder per game server you may open; it is read-only unless you have `files.write` on that
server. There is no shell access. The Files tab shows the port and the host key fingerprint to
compare when your app asks whether to trust the server.

By default SFTP listens on port 2022 of the same address as the web panel (`http.listen` or
`http.interface`). To reach it from the internet you would forward TCP 2022 on your router; it
is safer to use a VPN instead. Turn it off with:

```yaml
sftp:
  enabled: false
```

## Health endpoints

- `GET /healthz`: the process is up (always 200).
- `GET /readyz`: database and node agent work (503 otherwise). Docker's state is reported in
  the body but does not make the panel unready, so the UI can still explain the problem.
