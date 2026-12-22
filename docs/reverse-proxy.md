# Reaching the panel: LAN, VPN, reverse proxy, HTTPS

Pick one. All of them work with the default install.

## LAN only

The default `http.listen: 0.0.0.0:8420` serves plain HTTP on every interface. To serve only one
network, bind to its address:

```yaml
http:
  listen: 192.168.1.10:8420
```

## Tailscale (or another VPN)

The **Remote access** page installs and connects Tailscale ([guide](remote-access.md)).
No special configuration is needed: browse to `http://<tailscale-ip>:8420`. To make the panel
reachable **only** over Tailscale, bind to the Tailscale interface:

```yaml
http:
  listen: 0.0.0.0:8420
  interface: tailscale0
```

Traffic inside a WireGuard tunnel is already encrypted, so plain HTTP is acceptable there. This
is the recommended way to reach the panel from outside your home.

## Behind Caddy

Caddy gets Let's Encrypt certificates automatically.

```caddyfile
panel.example.com {
    reverse_proxy 127.0.0.1:8420
}
```

```yaml
# /etc/hearthkeep/config.yaml
http:
  listen: 127.0.0.1:8420
  trusted_proxies: [127.0.0.1]
  public_url: https://panel.example.com
```

## Behind nginx

WebSocket upgrade headers are needed for the live console (milestone 2).

```nginx
server {
    listen 443 ssl http2;
    server_name panel.example.com;
    ssl_certificate     /etc/letsencrypt/live/panel.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/panel.example.com/privkey.pem;

    client_max_body_size 0;          # large file uploads are chunked by the panel
    proxy_read_timeout 1h;           # long-lived console WebSockets

    location / {
        proxy_pass http://127.0.0.1:8420;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-Host $host;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
    }
}
```

Use the same `config.yaml` as for Caddy.

**Why `trusted_proxies` matters:** login rate limiting and the audit log use the client's IP.
Without `trusted_proxies`, every request appears to come from the proxy. With it set too
broadly, clients could forge their IP. List only your proxy's address.

## Self-signed HTTPS

```yaml
tls:
  mode: self-signed
```

The certificate covers the hostname, `localhost` and all of the machine's IP addresses. Browsers
show a warning until you trust it. Fine for a LAN; prefer a VPN or a proper certificate for
anything else.

## Built-in Let's Encrypt

Without Caddy, the panel can get its own free certificate from Let's Encrypt:

```yaml
http:
  listen: 0.0.0.0:443
  public_url: https://panel.example.com
tls:
  mode: acme
  domains: [panel.example.com]
  email: you@example.com   # optional
```

What it needs:

- A domain name that points to your public IP address (a DNS `A` record), and
- port **443** forwarded from your router to the panel. Let's Encrypt connects there to check
  that you own the domain. If port 80 is also forwarded, the panel uses it for the check too
  and sends plain-HTTP visitors to HTTPS.

The panel may use ports 443 and 80 because the service has the `CAP_NET_BIND_SERVICE`
capability and nothing else. Certificates are kept in `/var/lib/hearthkeep/tls/acme` and
renewed automatically about 30 days before they expire. If something goes wrong,
`journalctl -u hearthkeep` shows the reason; the usual ones are a DNS record that points
elsewhere and a port that isn't forwarded.

Let's Encrypt publishes every certificate it issues, so the domain name becomes public.
Expect automated login attempts once the panel is reachable. Turn on two-step login.

## Exposing the panel to the internet

The panel can control Docker, which is equivalent to root on the host. If you expose it:

- use HTTPS (Caddy or built-in Let's Encrypt above) and a long, unique password for every account,
- require two-step login for everyone (Security page in the panel),
- consider a VPN instead: it is safer and needs no open ports for the panel.
