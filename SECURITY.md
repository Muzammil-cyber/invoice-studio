# Security policy

## Reporting a vulnerability

Please report security problems privately, not in a public issue or pull request.

- Email: **security@example.com** _(placeholder: the maintainers replace this with a real
  address before the first release)_
- Or use GitHub's private vulnerability reporting on the repository's **Security** tab, if it
  is enabled.

Include what you found, the version (`invoice-studio version`), how to reproduce it, and what
an attacker could do. Please do not include real personal or financial data.

You can expect an acknowledgement within a few days, a fix or a mitigation plan for confirmed
issues, and credit in the changelog if you want it. Please give us reasonable time to release a
fix before you disclose the problem publicly.

## Supported versions

Security fixes go to the latest 1.x release. Upgrade before reporting if you are on an older one.

## What is in scope

The server, the web app, the Docker image, the Compose files and the documentation's
recommended setup. Examples: sign-in and session handling, access to files and backups,
request forgery, injection into documents or SQL, leaking AI keys or data.

Out of scope: problems that need an attacker who already controls your server, database or
`.env`; missing hardening on a deployment that ignores the [setup guide](docs/setup.md);
denial of service by an authenticated owner.

## Deployment basics

- Keep PostgreSQL private (the server Compose file does not publish it) and set a long random
  `POSTGRES_PASSWORD` before first start.
- Serve the app over HTTPS ([nginx](docs/nginx.md) or [Cloudflare Tunnel](docs/cloudflare-tunnel.md))
  and set `TRUSTED_PROXIES` to your proxy only.
- Keep AI keys in the environment. They are never stored in the database or shown in the app.
- Backups contain all of your data; store them somewhere only you can read.
