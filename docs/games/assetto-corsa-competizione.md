# Assetto Corsa Competizione

The ACC server only exists for Windows. Hearthkeep runs it with Wine.

## Getting the server

The server is only available to Steam accounts that own ACC. Either:

- **Download it with Steam:** an admin saves the account on the **Steam accounts** page, then
  you choose it in the server's **Settings → Steam account** and press **Install**. If Steam asks
  for a Steam Guard code (sent by email or shown in the Steam app), the server's page asks you for
  it. Steam then remembers the panel. A dedicated Steam account for servers is safest: anyone who
  can change this server's settings can choose a saved account.
- **Upload it:** on a Windows PC with Steam, install "Assetto Corsa Competizione Dedicated
  Server" (under Tools), zip its `server` folder, upload the zip on the **Files** tab, extract it
  so that `server/accServer.exe` exists, then press **Install**.

## Ports

Forward both the TCP and the UDP game ports (9231 by default) on your router.

## Settings

The form covers the server name, passwords, car group, rating requirements, track, weather and
session lengths. Everything else is in `server/cfg/*.json` on the **Files** tab. These files are
UTF-16; the editor shows them as normal text and saves them back as UTF-16. ACC rewrites them
when it stops, so the panel only changes them while the server is stopped.

Under Wine, ACC's `ignorePrematureDisconnects` must be `0`, so the panel keeps it at `0`.

## Not checked yet

Whether Debian 12's Wine 8.0 runs the current server, the default ports, and the newest track
IDs are listed as unverified in the template. If the server will not start, the console tab
shows Wine's errors; please open an issue with them.
