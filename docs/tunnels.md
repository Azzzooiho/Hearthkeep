# Friends from anywhere: playit.gg

Friends join through a company called playit.gg instead of straight at your home. They get an address at playit.gg, never see
your home address, and you open nothing on your router.

```
friend  →  playit.gg  →  your server
```

## Set it up

1. **Panel settings → Network → Friends from anywhere: playit.gg** → **Connect playit.gg**.
2. Open the page on playit.gg with the button, sign in or make a free account, and approve the machine called "Hearthkeep".
   Your password stays on playit.gg. The panel only gets a key for this one machine, and stores it encrypted.
3. Open the server's **Settings → Network** page and turn on **Let friends join from anywhere**.
4. After a minute the address appears, with a button to copy it.

You can turn the switch off at any time, also while people play. That, or deleting the server, removes the address. If you turn it on again, the address may be a different one.

## Which games work

| Game | Free plan | Remarks |
|---|---|---|
| Minecraft: Java Edition | Yes | The easiest. Tested with a real server over the internet |
| Minecraft: Bedrock Edition, and Bedrock players on a Java server | Yes | playit.gg gives an address, but Hearthkeep was never tried with a real phone or console. playit.gg calls this kind experimental |
| ARK: Survival Evolved and Ascended | Should work | This kind of connection was tested, ARK itself was not. The server moves to the port number playit.gg gives, at its next start |
| Assetto Corsa, Assetto Corsa Competizione | **No** | They need playit.gg's paid plan (about $5 a month). Never tried by Hearthkeep. Tailscale or an open port work without it |

The free plan has 4 TCP and 4 UDP ports. A Minecraft Java server takes one TCP port, a tunnel for Bedrock players takes more,
ARK: Survival Evolved takes three UDP ports and Survival Ascended one. When they run out, the panel says so. The numbers are playit.gg's, looked up in December 2026; see
[their prices](https://playit.gg/pricing).

## Everyone seems to come from one address

Through the tunnel, your server sees all players at the same address.

- **Banning an address would ban everybody.** The panel refuses it for such a server. Ban the player's name instead.
- **Paper's and Purpur's brake on joining** (one join every four seconds per address) is switched off while the tunnel is on,
  or friends would block each other. It comes back when you turn the tunnel off.
- **Paper and Purpur can see real addresses.** Stop the server and turn on **More choices → Pass on players' own addresses**. Then
  **nobody can join directly any more, not even at home**: everyone uses the playit.gg address.

## Bedrock players on a Java server

First use **Let Bedrock players join** on the server's **How to join** page. Then stop the server and turn on **More choices → Also let
Bedrock players in this way**. Phones and consoles then only join through playit.gg, also when they are at home. This needs a recent Geyser.

## You opened a port before?

After you turn the switch on, the same page shows **Close the old way in**: five steps from "let a friend try the new
address" to "check that it is closed".

- The check asks a website to try your old port. It only says **closed** when the server is running, the website could try
  that kind of port, and could not get in. In every other case it says it can't tell.
- **Your old address is still known** to whoever joined before. Closing the port keeps them out. A new address comes from
  your internet provider, often after the router was off for a night.
- **A public join page on DuckDNS still shows your home address.** The panel tells you when both are on.

## Good to know

- If playit.gg is down, friends can't join that way. At home and over Tailscale everything keeps working.
- playit.gg passes on the game's traffic, so it could see it. Minecraft: Java Edition encrypts its own when **Check accounts with Mojang** is on.
- A tunnel hides your address and closes your router. It doesn't decide who may join: keep the whitelist on.

## What the tunnel can reach

Only the game ports you switched on. Never the panel, file access (SFTP), the server's remote control (RCON) or Docker.

- The panel only offers ports that a game's template marks as public game ports.
- The machine's own firewall says the same once more. Even someone inside your playit.gg account can't point a tunnel at
  something else.
- playit.gg's program is their official container, fixed to one exact copy. It has no rights on the machine, can't write
  anything, and has a network of its own. It only runs while a server uses it.

## If it doesn't work

The server's **Settings → Network** page says what is wrong in plain words, and **Friends can't connect?** checks step by step.

| The panel says | What to do |
|---|---|
| playit.gg can't be reached | Wait. The panel keeps trying by itself |
| The machine was removed on playit.gg | Disconnect and connect again |
| No free ports left | Turn it off for another server, or delete old tunnels on playit.gg |
| Your email address isn't confirmed | Open the email from playit.gg |
| The gates are closed | Open them on the Safety check page |

Do you use `ufw`, and a sleeping Minecraft server doesn't wake up through the tunnel? Or can a Bedrock server not be reached?
**Friends can't connect?** sees that and offers to open the port in `ufw`.
