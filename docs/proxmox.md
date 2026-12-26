# Proxmox notes

## VM (recommended)

Create a Debian 12 or 13 VM:

- **CPU type:** `host`. This exposes the full instruction set, which matters for Java and
  Wine/Proton game servers.
- **Memory:** Minecraft wants 2–4 GiB per server and ARK: Survival Ascended 12 GiB or more. ARK: Survival Evolved wants about 8 GiB.
  Turn off ballooning, or set its minimum to what your servers need. The panel warns when the
  RAM you allocate to servers exceeds the host's.
- **Disk:** use VirtIO SCSI with `discard=on`. Game installs take 1–15 GiB each, plus backups.
- **Second disk for backups:** hand a USB disk to the VM with **Hardware → Add → USB Device**; see
  [backup-disk.md](backup-disk.md).
- **Network:** VirtIO. If the Proxmox firewall is enabled for the VM, allow the panel port
  (8420/tcp) and the game ports the panel lists for each server.

## LXC container (not recommended)

Docker can run inside LXC, but it needs extra privileges and is more fragile across Proxmox
upgrades. If you use LXC anyway:

- enable **nesting** (container → Options → Features → `nesting=1`),
- for unprivileged containers, also enable **keyctl** (`keyctl=1`).

Hearthkeep detects LXC at startup and shows a warning on the dashboard.

## Port forwarding

Players connect to your public IP, so each game server's player ports must be forwarded on
your router to the VM's LAN address. The panel shows the exact list for each server. Never
forward the panel port itself unless you have read [reverse-proxy.md](reverse-proxy.md).
