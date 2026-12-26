# Forgotten password

There is no email reset: Invoice Studio sends no email, and the only proof of
ownership it can rely on is access to the server. Set a new password with the command
line:

```sh
docker compose -f deploy/docker-compose.vps.yml exec app invoice-studio reset-password
```

It prints the owner's email, then waits. Type the new password (at least 10 characters)
and press Enter. The password is read from standard input, so
it never appears in your shell history or the process list. To script it:

```sh
printf '%s\n' "$NEW_PASSWORD" | docker compose -f deploy/docker-compose.vps.yml exec -T app invoice-studio reset-password
```

All sessions are signed out and the change is recorded in the audit log
(`owner.password_reset`, via `cli`). Then sign in with the new password.

If it says "no owner account yet", setup has not been completed: open the app and run
the setup wizard.

To change a password you know, use Settings → Account instead.
