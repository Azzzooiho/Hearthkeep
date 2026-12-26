# Compressed memory

Linux can squeeze the memory a game is not using right now, a bit like a zip file. More then fits into the same machine.
Hearthkeep offers this for **ARK: Survival Ascended**, which needs about 12 GB for one map, and for
**ARK: Survival Evolved**, which needs about 6 GB.

**It is a safety net, not extra memory.** It costs some processor power, and ARK can stutter for a moment when it needs
squeezed memory back. How much it saves with ARK has not been measured yet. If ARK runs fine without it, leave it off.

## Turn it on

1. In the panel, open **Panel settings**, then **Compressed memory**, and switch it on. It stays on after a restart of the
   machine.
2. Open your ARK server. On **Overview**, switch on **Compressed memory**.
3. Restart the ARK server.

You can also start with step 2: the page then offers a button for step 1. Only administrators can change the machine.

Below the switch you see how much is squeezed right now. "Ready" means that the machine has enough free memory and does not
need it.

## Is it worth it?

Play for an hour, then look at the line below the switch:

- **"3 GB is squeezed into 1 GB"** and the game feels fine: it saves 2 GB. Keep it.
- **The game stutters:** switch it off and restart the server. The machine then needs more memory, or ARK fewer players and mods.
- **"Ready" all the time:** you don't need it.

## Turn it off

Switch it off on the **Overview** page and restart the server. To turn it off for the whole machine too, stop your ARK server
and switch it off under **Panel settings**, **Compressed memory**.

## With a command instead

The switch does the same as these commands, run as `root` on the machine:

```bash
hearthkeep compressed-memory
```

```bash
hearthkeep compressed-memory --remove
```

## With Hearthkeep in Docker

The container cannot change the machine. On Debian or Ubuntu, run these on the machine itself instead of step 1:

```bash
sudo apt install -y systemd-zram-generator
```

```bash
printf '[zram0]\nzram-size = ram / 2\ncompression-algorithm = zstd\nswap-priority = 100\n' | sudo tee /etc/systemd/zram-generator.conf
```

```bash
sudo systemctl daemon-reload && sudo systemctl start systemd-zram-setup@zram0
```

## In a Proxmox container (LXC)

A container shares the memory settings of the Proxmox machine, so this does not work inside one. Use a VM.
