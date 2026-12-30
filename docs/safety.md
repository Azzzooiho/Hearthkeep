# The safety check, the fence and the front door

**Safety check** is in the menu, for admins. It answers one question: is anything open that shouldn't be? Every answer is
green, orange, red or grey. Grey means "couldn't check", with the reason. It never counts as good.

## The front door: who reaches the panel

The panel can refuse everyone who is not on your home network or on Tailscale, also when a port is open on your router. This
covers the sign-in page and file access (SFTP). It does not touch your game servers or the public join page.

- **New installations start locked**, except on a rented machine that is on the internet itself, or when the panel gets its
  own certificate from Let's Encrypt. Both need the internet to reach it.
- **Installations from before 3.0 stay as they were.** Click **Lock the front door** on the Safety check page. It first locks
  for one minute. If you don't confirm, it opens again by itself, even if the panel has crashed.

### Locked out?

Type this on the machine's own screen. It lets every device reach the sign-in page again:

```bash
sudo hearthkeep open-panel
```

With Docker, in the folder with `compose.yaml`:

```bash
docker compose exec hearthkeep hearthkeep open-panel && docker compose restart
```

You need this once on a rented server that only sees a private address of its own, as some big hosting companies do it: the
panel then takes it for a machine at home.

## The fence: what a game server reaches

A plugin or mod is a program from a stranger. Inside the fence it still has the internet, but not this machine, your router or
other devices in your home, and not your other game servers. Players join as usual.

- The fence is up for all servers, also the ones you already had.
- If a plugin really needs something at home, such as a database on another computer, open the server's **Network** page
  and turn on **This server may reach my home network**.
- **Bedrock servers can't be fenced.** The game has to be linked straight to the machine's network. Only use add-ons you trust.
- Looking up names (DNS, port 53) on your home network stays possible, because games need it.

## What it can't do

- **Stop a flood.** If someone sends enough traffic at your home address, your internet stops working, whatever is open or
  closed. Only hiding your address helps.
- **Take your address back.** Whoever has seen it still knows it.
- **Tell whether a mod is honest.** The fence only limits what a bad one can reach.

## Trying the ports from the internet

A check from inside your home can't see what your router lets through. With **Also try the ports from the internet** ticked,
the panel asks two websites to try up to ten ports: check-host.net and, for Minecraft, mcstatus.io. They get your home address
and the port numbers, and check-host.net keeps every test on a page anyone with the link can open. That is why it is never
done by itself. Ports that only a game can answer (UDP) can't be tested this way, and the page says so.

## For people who know firewalls

- The rules are one nftables table, `inet hearthkeep`. Nothing else writes to it, and Hearthkeep never changes the rules of
  Docker, ufw or you. A packet has to pass every table, so this one can only close things, never open them.
- Docker's published ports go past ufw. This table sits before Docker's own rules, so it does cover them.
- See them: `sudo nft list table inet hearthkeep`. They are loaded at start-up by `hearthkeep-gate.service`, before the network
  is up. Removing the package removes them.
- "Home" is 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 100.64.0.0/10 (Tailscale), their IPv6 counterparts, and the networks the
  machine is part of. The router's own address counts as a stranger, because some routers put it on every visitor from
  outside. At home, open the panel by the machine's own address, not by a DuckDNS name: that can go around through the router.
- The panel checks visitors itself as well, so one lock is left when the other fails.
