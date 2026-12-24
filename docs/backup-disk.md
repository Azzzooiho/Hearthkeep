# Backup disk

Backups are kept on the same disk as your servers. If that disk dies, both are gone. With a USB disk, every backup is
copied there by itself, and each copy is read back and checked.

It does not protect against fire, theft or a power surge at home. For that, keep a second disk somewhere else and swap
them now and then.

## Set it up

You need a USB disk that holds nothing you want to keep. **Everything on it is erased.**

1. Plug it into the Proxmox machine, the computer that Hearthkeep's virtual machine (VM) runs on.
2. In Proxmox, click the VM, then **Hardware → Add → USB Device**. Choose **Use USB Vendor/Device ID**, pick the disk and
   click **Add**.
3. Open the VM's console, sign in as root and run:

   ```bash
   hearthkeep backup-disk
   ```

   It lists the disks that nothing uses. Type the number of yours, then the words it asks for, such as `erase sdb`.
   Without exactly those words nothing is changed.
4. Open **Panel settings → Backup disk** and click **Look again**. Copying starts by itself, also for the backups you have.

If the command finds no disk, shut the VM down in Proxmox, start it, and run the command again.

Hearthkeep on a real machine instead of a VM: skip step 2.

## What is kept

For each server the newest 10 copies and one per day for 30 days; change it on the page. Pinned backups are always kept.
A backup you delete in the panel stays on the disk until the rule removes it, and its server's **Backups** page shows it
under **Only on the backup disk**. Copies of a server you deleted stay until you delete them on the **Backup disk** page.

When the disk is full, copying stops and the panel tells you. It never deletes more than the rule says to make room.

## Unplugging it

Unplugging it while nothing is being copied is fine. To be sure, run `hearthkeep backup-disk --remove` first. When it is
plugged in again, copying goes on by itself; after `--remove`, run `hearthkeep backup-disk` again, which keeps the files.
After 10 minutes without the disk, the panel says that it is missing.

## When the machine died

1. Make a new VM and install Hearthkeep, as in [Getting started](getting-started.md).
2. Hand the disk to it (steps 1 and 2 above) and run `hearthkeep backup-disk`. It recognises its own disk and **does not
   erase it**.
3. Open **Panel settings → Backup disk** and click **Bring back** next to each server. The game is downloaded again; the world, settings and
   mods come from the newest copy.

Not on the disk: people and their access, the panel's own settings, schedules, statistics and memories, and Steam accounts.
Set those up again.

## Good to know

- **The disk is not encrypted.** Whoever holds it can read your worlds and the passwords in the servers' settings.
- Programs on the disk cannot be run, and the panel can only write in the disk's `copies` folder.
- A copy is an ordinary `.tar.zst` file with a small `.json` file next to it, so you can also open it without Hearthkeep.
