# Getting started (no experience needed)

This guide takes you from nothing to friends playing on your Minecraft server. It assumes you
have a Proxmox machine and a web browser, and nothing else. It takes about 30 minutes.

Words you'll see:

- **VM (virtual machine):** a pretend computer that runs inside your Proxmox machine.
- **Terminal / shell:** a window where you type commands. In Proxmox, it's the **Console**
  button of a VM.
- **IP address:** the number other devices use to reach a machine, like `192.168.1.50`.

## 1. Make a Debian VM in Proxmox

1. Download the Debian "netinst" ISO from debian.org (the big **Download** button on the home
   page gives the file ending in `amd64-netinst.iso`). Debian 13 and 12 both work.
2. In Proxmox, click your storage (often `local`), then **ISO Images → Upload**, and pick the file.
3. Click **Create VM** (top right) and fill in:
   - **General:** a name, for example `games`.
   - **OS:** choose the Debian ISO you uploaded.
   - **System:** leave as is.
   - **Disks:** 64 GB is plenty for a few Minecraft servers. Tick **Discard**.
   - **CPU:** 4 cores. Set **Type** to `host`.
   - **Memory:** 8192 MB for Minecraft (16384 or more if you want ARK). Open **Advanced** and
     untick **Ballooning Device**.
   - **Network:** leave as is.
4. Start the VM and open its **Console**. Install Debian:
   - Choose **Install** (not graphical), then your language and keyboard.
   - Pick any root password and write it down. Create a user too.
   - At **Software selection**, untick **Debian desktop environment** and **GNOME**, and tick
     **SSH server** and **standard system utilities**.
   - Say **Yes** to installing GRUB, on the only disk.
5. When it restarts, log in on the console as `root` with the password you chose.

## 2. Install Hearthkeep

Type this line exactly and press Enter (one line):

```bash
apt-get install -y curl && curl -fsSL https://raw.githubusercontent.com/azzzooiho/hearthkeep/main/packaging/install.sh | bash
```

It takes a few minutes. At the end it shows something like:

```text
==> Hearthkeep is running.
  Open one of these addresses in your browser:
    http://192.168.1.50:8420

  First-run setup token (you will be asked for it):
    ABCDE-FGHIJ-KLMNO-PQRST
```

Write down the address and the token.

## 3. Create your admin account

1. On your computer or phone (on the same home network), open the address from step 2.
2. Type the setup token, pick a username and a long password.
3. Go to **Your account** and turn on **two-step login**. Scan the QR code with an app such as
   Google Authenticator, Microsoft Authenticator or Aegis, and save the recovery codes somewhere
   safe.

The panel then opens **the tour**: six steps from here to a friend joining. It checks each one for real, and you can
leave it and come back. The rest of this guide explains the same steps in more detail.

## 4. Make a Minecraft server

1. Click **Servers → New server**.
2. Choose **Minecraft: Java Edition**, give it a name, tick **I accept the** licence box, and
   click **Create server**. The first install downloads Java and the game; give it a few minutes.
3. When it says **Resting**, click **Start**. When it says **Awake**, it's ready.
4. In Minecraft, add a server with the address under **Players → How to join → All addresses of this server**, **At home**.

That works for people in your house. For friends elsewhere, see the next step.

## 5. Let friends join from the internet

**Playing Minecraft? The easiest and safest way is [playit.gg](tunnels.md).** Friends get an address, never see your home's,
and you change nothing on your router. Connect a free account under **Panel settings → Network**, then turn on **Let friends join
from anywhere** on the server's **Settings → Network** page. You can skip the rest of this step.

The other way: your router sends game traffic to the VM. This is called **port forwarding**. Everyone who joins can then see your home address.

**Try the easy way first:** open the server's **Settings → Network** page and turn on **Open this port on my
router automatically**. If your router allows it, you are done: skip to step 4. If not, the page
says why, and you do it by hand:

1. Under **Your router → Do it by hand** the page lists each port, its protocol and the
   address to send it to (your VM).
2. Log in to your router (often `http://192.168.1.1`; the address and password are usually on a
   sticker on the router) and find **Port forwarding** (sometimes called NAT or Virtual server).
3. Add each rule the page shows: the port, the protocol (TCP or UDP) and the VM's address.
4. Give friends the address **Over the internet** from **Players → How to join**. Many home connections get a new address
   now and then. **Panel settings → Network → DuckDNS** gives you a free name, such as
   `myhome.duckdns.org`, that keeps working.

Don't want to explain it to every friend? **Players → How to join** has the steps for each device.
Press **Copy as text** and paste them into your chat.

**Let friends ask by themselves.** Turn on the whitelist in the server's settings, then **How to join → A link for
friends**. Your friend opens the link, types their player name and asks. You see a number on the **How to join** tab,
press **Approve**, and they see how to connect, even while the server is stopped. To make the link work outside your
home:

1. Set up DuckDNS (see above).
2. On the same page, turn on **Public join page**. After a minute or two it says the page is on.
3. Turn on **Open the port on my router automatically**, or forward port 8443 (TCP) to your VM by hand.
4. Test the link with your phone on mobile data. If it doesn't open, press **Check the page**.

This opens only the join page, never the panel. The link has your DuckDNS name in it, so share it with people you trust.

**Friends on a phone, tablet or console?** They play Minecraft's *Bedrock* edition. Stop your
server, open **How to join** and turn on **Let Bedrock players join**, then start it again. They
use a second port (19132), which your router must also let through, for both **TCP and UDP**.

**Friends can't connect?** Start the server, open **Settings → Network** and press **Check
connection**. It checks everything in order and tells you what to fix. Don't test the internet
address from your own Wi-Fi, because many routers can't do that; use a phone on mobile data.

**Do not forward port 8420** (the panel itself). Read [reverse-proxy.md](reverse-proxy.md)
first if you want to use the panel from outside your home; a VPN such as Tailscale is the
safest way.

## 6. Bring your own world (optional)

Have a world from playing alone? Stop your server, open **World → Worlds** and drop your world on
the page. **Where do I find my world?** there shows how to get it out of the game. Your server's
current world stays, and you can switch back any time.

Changed a setting and something broke? **Settings → Game settings → History** shows every change, and **Go back to
this** undoes it. Only import worlds from people you trust: a world can contain command blocks.

## 7. Make it yours (optional)

- **Look:** on the server's **Overview**, press **Change look** for a banner, icon, color and tagline.
  Friends see it on the join page too, and in Minecraft's own server list if you tick that.
- **Sounds:** press the speaker under the picture on the home page for a soft crackle, a chime when a server is
  ready and a low tone when something fails. **Your account** has the volume, and can start the tour again.
- **Leaderboards:** Minecraft Java servers count playtime, distance, deaths and sillier things by themselves. A friend
  who doesn't want to be on them can be hidden, or hide themselves on the join page.
- **Game rules:** keep your items when you die, skip the night with fewer sleepers, and more. The
  **World → Game rules** page explains each one.
- **Modpacks:** under **New server → Minecraft: Java Edition → A modpack** you search Modrinth or choose a pack
  file. You see the memory and disk space it needs first. Everyone who plays needs the same pack; the server's
  **How to join** page gives them the right version. Updates are under **Settings → Mods**.
- **Plugin bundles:** on a Paper server, **Settings → Mods** has sets that go well together, such as homes
  and teleports, land claims, or sitting on stairs. Untick what you don't want. Restart the server
  afterwards.

## 8. Let servers stop by themselves (optional)

A running server uses memory even when nobody plays. On its page, under **Manage**, choose
**Stop when nobody plays**. For Minecraft Java you can also turn on **Start again when a friend
joins**: your friend sees "Starting up, join again in a moment", waits about a minute and joins
again. It works for people who have played there before or are on the whitelist. Friends on phones
and consoles can't wake it up: start it from the panel for them.

If friends can't wake the server, open **Settings → Network** and press **Check connection** while it
is asleep: this machine's firewall may block the port.

## 9. Invite friends to the panel (optional)

**People → Invite someone** makes a link. Choose what your friend may do (for example start and stop
one server, but not delete it) and send them the link.

## 10. Put the panel on your phone (optional)

Open the panel on your phone and go to **Your account → Use it like an app**. It tells you the
steps for your phone. On Android, a real app needs an address that starts with `https://` (see
[reverse-proxy.md](reverse-proxy.md)). Without it you can still add a shortcut.

Working on your servers and don't want friends to start them? Turn on **Maintenance mode**: under
**Panel settings → Machine** for all servers, or on one server's **Overview** page.

## Keep a second copy of your backups

Backups are on the same disk as your servers. Plug a USB disk into the Proxmox machine and Hearthkeep copies every backup
there by itself. The page **Panel settings → Backup disk** shows how, and [Backup disk](backup-disk.md) has the details.

To hear about it when a friend wants to join, a server crashes or a backup goes wrong, connect a Discord channel on the
**Panel settings → Messages** page.

## Something went wrong?

On the VM console, these show what the panel is doing:

```bash
systemctl status hearthkeep
```

```bash
journalctl -u hearthkeep -n 50
```

Logged in as `root` on the console (Debian has no `sudo` unless you installed it, so these use
`runuser`, which does the same thing for root):

- Forgot your password: `echo 'a-new-long-password' | runuser -u hearthkeep -- hearthkeep reset-password admin`
- Lost your phone and recovery codes: `runuser -u hearthkeep -- hearthkeep reset-2fa admin`
- See the setup token again: `hearthkeep setup-token`

To update later, open **About** in the panel and press **Update now**. If the panel itself does not
open, run the install line from step 2 again. Your servers and settings are kept.
