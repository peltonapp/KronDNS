# KronDNS

Self-hosted dynamic DNS for people with more than one machine and more than one person. KronDNS finds your
public address (or receives it from a router or script) and keeps your DNS records at your provider up to date.
One static Go binary with the web interface inside, SQLite for storage. Successor to CronDNS.

## Install

You need Docker with the compose plugin.

```sh
curl -fsSL https://github.com/TRC-Loop/KronDNS/releases/latest/download/install.sh | sudo bash
```

It writes `docker-compose.yml` and a `.env` with fresh secrets to `/opt/krondns`, starts KronDNS and prints the
one-time setup code. Open the address it prints and follow the wizard. Updates can then be done in the web
interface (Settings, About) or with `docker compose pull && docker compose up -d`.

**Back up `KRONDNS_SECRET_KEY` (in `.env`).** It encrypts the provider credentials and is deliberately not part of
any backup. Without it a restored database cannot use them.

## What it does

- **Hosts** are domain names whose address KronDNS keeps current. The address comes from the server itself (several
  independent echo services and STUN, trusted only when they agree) or from a device that reports it: a webhook with a
  token, or the dyndns2 protocol that routers speak.
- **Providers:** Cloudflare, DigitalOcean, Gandi, deSEC, Porkbun, Namecheap, Strato, DuckDNS, any dyndns2 service
  (No-IP, Dynu, DynDNS, FreeDNS, Hurricane Electric…) and a custom URL for anything else. A new provider is one file
  in `internal/provider`.
- **People:** several accounts with roles, invites by link or email, password and sessions management,
  two-factor sign-in (authenticator app with recovery codes) and passkeys. A host can be shared with other
  accounts as viewer (look) or editor (also update it and manage its tokens); the owner keeps control.
- **Audit log:** who did what and when (sign-ins, changes, sharing, settings, backups), searchable, exportable as CSV,
  with a history per host.
- **Check interval:** a slider from every 10 seconds to once a year, or manual only (webhook, Update now, devices).
- **Alerts** per person: a domain update that gave up, the address changed, the address keeps changing. By email,
  ntfy (self-hostable) or Pushover.
- **Backups** every night (opt-in), restore from the web interface, a backup before every update.
- **Updates** from the web interface, with progress and a safety backup.
- Lists everywhere are paged, sorted and searched on the server (`mode:push status:error provider:cloudflare`),
  with bulk actions.
- Light and dark theme, with the system setting by default.

## Command line

The same binary is the command line. It works on the same database while the server runs:

```sh
docker compose exec krondns /krondns users list
docker compose exec krondns /krondns users reset-password arne
docker compose exec krondns /krondns hosts add home.example.com --credential main --mode push
docker compose exec krondns /krondns hosts list status:error
docker compose exec krondns /krondns hosts share home.example.com bob viewer
docker compose exec krondns /krondns audit list action:host
docker compose exec krondns /krondns backup create
```

`/krondns users|hosts|credentials|backup|audit` lists what each can do; every list takes `--json`. Destructive
commands need `--yes`. `users reset-2fa` turns off two-factor sign-in for someone who lost their phone.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `KRONDNS_SECRET_KEY` | required | base64 key, 32 bytes (`openssl rand -base64 32`) |
| `KRONDNS_ADDR` | `:8080` | listen address. The image takes its default from the build argument `PORT` (`docker build --build-arg PORT=7439 .`), which also sets `EXPOSE` and the health check |
| `KRONDNS_DB` | `krondns.db` | SQLite file (`/data/krondns.db` in the image) |
| `KRONDNS_BACKUP_DIR` | `backups/` beside the database | |
| `KRONDNS_DETECT_INTERVAL` | `60s` | default for how often the address is looked up; Settings, IP detection overrides it (10s to 1 year, or manual) |
| `KRONDNS_ALLOW_PRIVATE_TARGETS` | `false` | let dyndns2 and custom-URL providers reach private network addresses |
| `KRONDNS_TRUSTED_PROXIES` | empty | reverse proxies whose `X-Forwarded-For` / `X-Real-IP` are believed, comma-separated addresses or CIDRs (`10.0.0.0/8,172.16.0.0/12`). Needed behind a proxy: without it every client appears as the proxy, so the "caller's address" of a webhook, rate limits and the audit log all show the proxy |
| `UPDATER_URL`, `UPDATER_SECRET` | set by the compose file | in-app updates; remove the `updater` service to turn them off |

Everything else is set in the web interface. Put KronDNS behind a reverse proxy that terminates HTTPS and forwards
`Host`; passkeys need HTTPS and use the **public URL** from Settings, Instance as their identity.

## Develop

```sh
make build    # web interface, then the binary
make run
make test     # go test ./...
cd web && npm run check && npm test
```

Go 1.26, SvelteKit with Svelte 5. See [docs/architecture.md](docs/architecture.md) for how it fits together,
[RELEASING.md](RELEASING.md) for cutting a release and [CHANGELOG.md](CHANGELOG.md).

## Status

Development builds report `0.0.0-indev`; the first release will be `1.0.0`. Not yet verified on real systems: the
Docker image and updater sidecar, and every provider except Cloudflare's request shapes (written from the providers'
documentation, tested against mocks).

## License

See [LICENSE](LICENSE).
