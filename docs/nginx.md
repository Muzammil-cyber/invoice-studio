# nginx reverse proxy

Use this when Invoice Studio runs on a server and nginx on the same server serves
HTTPS. A ready-to-edit file is in [`deploy/examples/nginx.conf`](../deploy/examples/nginx.conf).

## 1. Run the app for a proxy

Use [`deploy/docker-compose.vps.yml`](../deploy/docker-compose.vps.yml) ([setup](setup.md)).
It publishes the app on `127.0.0.1:8080` only, so only nginx on the same machine can
reach it.

## 2. Get a certificate

With certbot (see <https://certbot.eff.org>):

```sh
sudo certbot certonly --nginx -d invoices.example.com
```

## 3. Configure nginx

Copy `deploy/examples/nginx.conf` to `/etc/nginx/conf.d/invoice-studio.conf`, replace
`invoices.example.com` (twice in `server_name`, twice in the certificate paths), then:

```sh
sudo nginx -t && sudo systemctl reload nginx
```

What the file does:

| Setting                                          | Why                                                                                                                                                                                                                           |
| ------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Redirect port 80 to HTTPS                        | The session cookie is `Secure`; it is not sent over plain HTTP.                                                                                                                                                               |
| `client_max_body_size 10m`                       | The app accepts logos up to 5 MB and CSV imports up to 2 MB. nginx's default of 1 MB would reject logos.                                                                                                                      |
| `X-Forwarded-For`, `X-Forwarded-Proto`           | Tell the app the visitor's address and that the request was HTTPS.                                                                                                                                                            |
| `X-Forwarded-Host $http_host`                    | The app compares this with the page's `Origin` on every sign-in and change (CSRF protection). Send the public host, with the port if it is not 443; a wrong value makes sign-in fail with "request must come from this site". |
| `proxy_read_timeout 120s`, `proxy_buffering off` | PDF renders and backup downloads can be slow or large.                                                                                                                                                                        |
| HSTS header                                      | Tells browsers to use HTTPS for this site.                                                                                                                                                                                    |

## 4. Tell the app which proxy to trust

The app only believes `X-Forwarded-For` from addresses in `TRUSTED_PROXIES`;
otherwise every visitor looks like the proxy and sign-in rate limits and the session
list show the wrong address.

nginx on the host reaches the published port through the Docker network, so the app
sees the request coming from the network's gateway. `docker-compose.vps.yml` pins the
network to `172.29.7.0/24` and sets `TRUSTED_PROXIES: 172.29.7.0/24` for you. If you
change the subnet, change both. If you run nginx as a container on the same compose
network instead, trust that network's subnet and proxy to `http://app:8080`.

If you use your own compose file, find the address the app sees:

```sh
docker compose logs app | tail      # request logs
docker network inspect invoice-studio_default --format '{{range .IPAM.Config}}{{.Subnet}} {{.Gateway}}{{end}}'
```

## 5. Check

```sh
curl -sI https://invoices.example.com/api/v1/health      # HTTP/2 200
```

Sign in at <https://invoices.example.com>. If it fails, see
[troubleshooting](troubleshooting.md#sign-in-fails-behind-a-proxy).

## Cloudflare in front of nginx

If the domain is proxied by Cloudflare (orange cloud) and then nginx, add Cloudflare's
published address ranges to `TRUSTED_PROXIES` as well and tell nginx to use
`CF-Connecting-IP` (ngx_http_realip_module). Or skip nginx and use the
[tunnel](cloudflare-tunnel.md).
