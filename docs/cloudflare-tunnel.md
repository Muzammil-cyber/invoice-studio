# Cloudflare Tunnel

A tunnel lets Cloudflare reach your server without opening any port. `cloudflared`
connects outwards to Cloudflare, and Cloudflare serves your domain over HTTPS. You need a
Cloudflare account with your domain on it. An example config is in
[`deploy/examples/cloudflared/config.yml`](../deploy/examples/cloudflared/config.yml).

## 1. Run the app

Use [`deploy/docker-compose.vps.yml`](../deploy/docker-compose.vps.yml) ([setup](setup.md)). It publishes the app on
`127.0.0.1:8080`, which is where `cloudflared` on the same machine connects.

## 2. Create the tunnel

Install `cloudflared` (see Cloudflare's documentation), then:

```sh
cloudflared tunnel login
cloudflared tunnel create invoice-studio          # prints the tunnel ID and writes a credentials file
cloudflared tunnel route dns invoice-studio invoices.example.com
```

## 3. Configure it

Copy the example to `/etc/cloudflared/config.yml` and replace `<TUNNEL_ID>`, the
credentials path and `invoices.example.com`. The `ingress` rules send your hostname to
`http://127.0.0.1:8080`; the final `http_status:404` rule is required.

```sh
cloudflared tunnel ingress validate
sudo cloudflared service install
```

## 4. Trusted proxy address

Traffic comes from `cloudflared` on the host, so the app sees the Docker gateway
address and the compose file's `TRUSTED_PROXIES` already covers it. The visitor's real
address is not forwarded in `X-Forwarded-For` by `cloudflared`, so rate limits and the
session list may show the proxy's address. This does not affect security of sign-in.

## 5. Check

Open `https://invoices.example.com`, complete the setup wizard and sign in. Sign-in
checks the page's `Origin` against the host, so keep `httpHostHeader` in the config set
to your public hostname.

## Notes

- Do not publish port 8080 on the internet as well; the tunnel is the only way in.
- Cloudflare terminates TLS, so Cloudflare can technically see traffic. If that is not
  acceptable, use [nginx](nginx.md) with your own certificate.
- Add Cloudflare Access in front if you want a second login before the app.
