# Hearthkeep in Docker

The same panel as the normal installation, in a container. Choose this if you already have a Linux machine with Docker
and want everything to stay in one folder. Starting from nothing? The [normal installation](getting-started.md) is easier
and can do a little more.

| | Normal installation | Docker |
|---|---|---|
| Games, backups, join page, Discord, **Update now** | Yes | Yes |
| Safety check, and a fence that keeps game servers away from your home | Yes | Yes |
| Friends from anywhere (playit.gg), Close the gates | Yes | Yes |
| Opens ports in the machine's firewall (ufw) | With a click | The panel shows the command |
| Installs Tailscale | With a click | The panel shows the commands |
| Prepares a USB backup disk | With one command | By hand, see below |

**You need** Linux on an ordinary PC or server processor (x86_64) and Docker 24 or newer with Docker Compose. Docker Desktop
on Windows or Mac does not work: players could not reach your servers. Not tried yet: NAS systems, Podman, Docker without
root and machines with SELinux.

> **Good to know:** the panel starts your game servers through Docker, which gives it full control of the machine. That is
> the same as with the normal installation; a container does not change it. Don't open port 8420 to the internet.

> **Containers that come and go:** for the fence, the gates and the safety check, the panel now and then starts a small extra container
> for about a second. It has no access to Docker or your files. The one for the fence and the gates may change the machine's network
> rules; the others may only look: at open ports, and at which updates wait on Debian or Ubuntu.

## Install

1. On the machine, run this line. It makes a folder `hearthkeep`, downloads one small file and starts the panel:

   ```bash
   mkdir -p hearthkeep && cd hearthkeep && curl -fsSLO https://raw.githubusercontent.com/azzzooiho/hearthkeep/main/packaging/docker/compose.yaml && docker compose up -d
   ```

2. Show the setup token:

   ```bash
   docker compose exec hearthkeep hearthkeep setup-token
   ```

3. Open `http://<address of the machine>:8420` in a browser, enter the token and make your account.

If Docker says "permission denied", put `sudo` in front of `docker`.

Everything is in that folder: worlds, backups and accounts in `data`, settings and the key for saved passwords in `config`.
Your time zone, for schedules, is the line `TZ` in `compose.yaml`, for example `Europe/Paris`. After changing the file, run
`docker compose up -d` in the folder.

## Update

Use **Update now** on the **About** page. Your servers keep running. If the new version does not start, the old one comes back by
itself.

If the panel does not start any more, run this in the folder:

```bash
docker compose pull && docker compose up -d
```

Keep `:latest` in `compose.yaml`; with a fixed version there, **Update now** is off. **Update now** also checks the project's
signature. `docker compose pull` relies on GitHub alone.

## Useful commands

Run them in the folder with `compose.yaml`.

| To | Command |
|---|---|
| See what the panel says | `docker compose logs -n 50` |
| Restart the panel | `docker compose restart` |
| Set a new password | `echo 'a-new-long-password' \| docker compose exec -T hearthkeep hearthkeep reset-password admin` |
| Turn off two-step login | `docker compose exec hearthkeep hearthkeep reset-2fa admin` |

| Get back in when the panel only answers at home and you are locked out | `docker compose exec hearthkeep hearthkeep open-panel && docker compose restart` |

Stopping the panel does not stop your game servers: each one has a container of its own.

## Backup disk

**This erases the disk.** Take one that holds nothing you want to keep, and be sure of its name.

1. Plug it in and find its name, for example `sdb`, by its size:

   ```bash
   lsblk -o NAME,SIZE,MODEL,MOUNTPOINTS
   ```

2. Erase it and give it a label. **Replace `sdX` with the name you found:**

   ```bash
   sudo mkfs.ext4 -L hearthkeep /dev/sdX
   ```

3. Connect it now and at every start of the machine:

   ```bash
   sudo mkdir -p /mnt/hearthkeep && echo 'LABEL=hearthkeep /mnt/hearthkeep ext4 noexec,nosuid,nodev,nofail 0 2' | sudo tee -a /etc/fstab && sudo systemctl daemon-reload && sudo mount /mnt/hearthkeep
   ```

4. In `compose.yaml`, remove the `#` in front of `- /mnt/hearthkeep:/mnt/hearthkeep:rslave`, and run `docker compose up -d`.
5. Open **Panel settings → Backup disk** and click **Look again**.

Everything else in [Backup disk](backup-disk.md) is the same.

## Move an existing installation to Docker

Your servers, accounts and settings stay. Make a backup of your servers first, and never run both at the same time.

1. Stop the normal installation and keep it from starting again:

   ```bash
   sudo systemctl disable --now hearthkeep hearthkeep-helper.socket hearthkeep-update hearthkeep-gate
   ```

2. Get `compose.yaml` as in **Install**, but leave out `&& docker compose up -d`.
3. In `compose.yaml`, change the two folders:

   ```yaml
       volumes:
         - /var/lib/hearthkeep:/var/lib/hearthkeep
         - /etc/hearthkeep:/etc/hearthkeep
   ```

   With a backup disk, remove the `#` in front of its line too.
4. Run `docker compose up -d`.

To go back: `docker compose down`, then
`sudo systemctl enable --now hearthkeep hearthkeep-helper.socket hearthkeep-update hearthkeep-gate`. The normal installation must then be at
least as new as the one in Docker was.

## Remove it

```bash
docker compose exec hearthkeep hearthkeep uninstall && docker compose down
```

This removes the game servers' containers, the fence and the panel. Your worlds and backups stay in the folder until you delete it.
