# Playing and managing from outside your home

There are four ways for friends to reach your servers:

| Way | Good for | What friends need |
|---|---|---|
| **[playit.gg](tunnels.md)** (the server's **Network** page) | Minecraft with friends, without showing your home address. Not for Assetto Corsa on the free plan | Nothing |
| Open a port on your router (the server's **Network** page) | Public servers, many players | Nothing |
| **Tailscale** (the panel's **Remote access** page) | Playing with a few friends, reaching the panel yourself, connections where ports cannot be opened | The Tailscale app and an account |
| **ZeroTier** with your own controller (below) | People who want to run everything themselves | The ZeroTier app |

## Tailscale

1. Open **Panel settings → Remote access** and press **Install Tailscale**.
2. Press **Sign in**, open the page it shows and sign in. The light turns green by itself.
3. Install Tailscale on your own phone or computer with the same account. The page shows the
   panel's address for your devices.
4. For friends: open [Tailscale's list of machines](https://login.tailscale.com/admin/machines),
   choose **Share** in this machine's menu, and send them the link. They use their own account and
   reach only this machine. ([Tailscale's guide to sharing](https://tailscale.com/docs/features/sharing))
5. Give them the address from the server's **How to join** page, with "Tailscale" chosen as the place.

Good to know:

- **Sign-ins run out** after some months. Choose **Disable key expiry** in the machine's menu on
  Tailscale's site, or the machine disappears one day.
- **Friends can open the panel's login page too.** Use strong passwords and two-step login. Tailscale's
  access rules can limit friends to the game's port.
- Installing adds Tailscale's own package source for Debian, so your system's normal updates keep
  Tailscale up to date. To remove it completely: `sudo apt purge tailscale` and delete
  `/etc/apt/sources.list.d/tailscale.list`.

## ZeroTier with your own controller

This is for people who are comfortable with a terminal. The panel does not install or check any of it.

ZeroTier connects devices much like Tailscale does. A *controller* decides who may join a network.
ZeroTier's website offers one, with limits on the free plan.
[ZTNET](https://github.com/sinamics/ztnet) is a web page and controller you run yourself.

**Use a separate VM for ZTNET, not the one with Hearthkeep.** It runs a database, a web page and a
ZeroTier service that controls the machine's network. Next to your game servers, a mistake or a break-in
there would reach everything.

1. Create a small Debian VM and install ZTNET with
   [its own instructions](https://ztnet.network). Give it a strong admin password, and do not open its
   web page to the internet.
2. In ZTNET, create a network. Note its ID (16 letters and digits). Keep it **private**, so that
   every device needs your approval.
3. On the Hearthkeep VM, install ZeroTier as described on
   [its download page](https://www.zerotier.com/download/), then join:

   ```bash
   sudo zerotier-cli join YOUR_NETWORK_ID
   ```

4. In ZTNET, approve the new device. It gets an address on your network.
5. Friends install ZeroTier, join the same ID, and you approve them.
6. They connect to the Hearthkeep VM's ZeroTier address and the server's port, for example
   `10.121.15.5:25565`. The panel does not show this address.

Everyone you approve can reach every device in the network, not only the game server. Add only the
devices that need it.
