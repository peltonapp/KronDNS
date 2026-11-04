<p align="center">
  <img src="docs/assets/wordmark.svg" alt="KronDNS" width="560">
</p>

<p align="center">
  <strong>Self-hosted dynamic DNS for people with more than one machine and more than one person.</strong><br>
  KronDNS finds your public address, or receives it from a router or a script, and keeps your DNS records at your provider up to date.<br>
  One static Go binary with the web interface inside, SQLite for storage. Successor to <a href="https://github.com/TRC-Loop/CronDNS">CronDNS</a>.
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#first-steps-in-the-web-interface">First steps</a> ·
  <a href="#keep-an-address-current">Devices and routers</a> ·
  <a href="#behind-a-reverse-proxy">Reverse proxy</a> ·
  <a href="#backups-and-the-secret-key">Backups</a> ·
  <a href="#troubleshooting">Troubleshooting</a>
</p>

---

## What it does

- **Hosts** are domain names whose address KronDNS keeps current. The address comes from the server itself (several
  independent echo services and STUN, trusted only when they agree) or from a device that reports it: a webhook with a
  token, or the dyndns2 protocol that routers speak. Records are only written when the address really changed.
- **Providers:** Cloudflare, DigitalOcean, Gandi, deSEC, Porkbun, IONOS (DNS API or its Dynamic DNS update address), Namecheap, Strato, DuckDNS, any dyndns2 service
  (No-IP, Dynu, DynDNS, FreeDNS, Hurricane Electric…) and a custom URL for anything else. A new provider is one file
  in `internal/provider`.
- **People:** several accounts with roles, invites by link or email, two-factor sign-in (authenticator app with
  recovery codes) and passkeys. A host can be shared with other accounts as viewer (look) or editor (also update it and
  manage its tokens); the owner keeps control. Sign-ins are rate limited, with an optional proof-of-work check.
- **Audit log:** who did what and when (sign-ins, changes, sharing, settings, backups), searchable, exportable as CSV.
- **Alerts** per person: a domain update that gave up, the address changed, the address keeps changing. By email,
  ntfy (self-hostable) or Pushover.
- **Backups** every night (opt-in), restore from the web interface, and a backup before every update.
- **Wildcards** (`*.example.com`), several domains per credential, and a command line for everything.

## Quick start

You need a Linux server (or any machine) with Docker and the compose plugin, and a DNS provider account whose DNS you
want to keep current.

### Option 1: the installer

```sh
curl -fsSL https://github.com/TRC-Loop/KronDNS/releases/latest/download/install.sh | sudo bash
```

It downloads `docker-compose.yml` and checks its checksum, writes a `.env` with fresh secrets to `/opt/krondns`,
starts KronDNS and prints the one-time setup code. Choose another folder or port with
`... | sudo bash -s -- --dir /srv/krondns --port 7439`.

> The installer downloads from a published release. Until the first release exists, use option 2 or 3.

### Option 2: Docker, built from source

```sh
git clone https://github.com/TRC-Loop/KronDNS.git && cd KronDNS
echo "KRONDNS_SECRET_KEY=$(openssl rand -base64 32)" > krondns.env   # keep this file, see below
docker build -t krondns .
docker run -d --name krondns --restart unless-stopped \
  -p 8080:8080 -v krondns-data:/data --env-file krondns.env krondns
docker logs krondns 2>&1 | grep 'SETUP CODE'
```

Use a **named volume** (as above). With a bind mount such as `-v /srv/krondns:/data`, the folder must be writable by
the container's user: `chown 65532:65532 /srv/krondns`. The container does not run as root.

To serve on another port, change the left side of `-p` (`-p 7439:8080`). KronDNS itself keeps listening on 8080
inside the container.

### Option 3: the binary

```sh
make build                                   # needs Go 1.26 and Node 22
export KRONDNS_SECRET_KEY="$(openssl rand -base64 32)"
KRONDNS_DB=/var/lib/krondns/krondns.db KRONDNS_ADDR=:8080 ./bin/krondns
```

### Then

Open `http://<your-server>:8080`, enter the setup code from the log, and follow the wizard (account, instance name,
public URL, optional email and backups). Updates are done in the web interface (Settings, About) or, for the compose
install, with `docker compose pull && docker compose up -d`.

> **Back up `KRONDNS_SECRET_KEY`.** It encrypts the provider credentials and is deliberately not part of any
> backup. Without it a restored database cannot use them. Keep it somewhere other than the server.

## First steps in the web interface

1. **Add a credential** (Credentials, *Create credential*): pick your provider and paste the API token or password.
   KronDNS checks it before saving. For Cloudflare use an API token with *Zone / Zone / Read* and
   *Zone / DNS / Edit*; the dialog has a button that opens Cloudflare's token page with both preselected.
   Secrets are encrypted and never shown again; you can edit a credential later and leave the secret empty to keep it.
2. **Add a host** (Hosts, *Add host*): the domain (`home.example.com`, or `*.home.example.com` for a wildcard), the
   credential, and how its address is found:
   - **Auto-detect**: KronDNS looks up the public address of the machine it runs on. Use this when KronDNS runs at the
     place whose address you want to publish.
   - **Push**: a device tells KronDNS its address (a router, a script, a machine somewhere else). You get a token for
     it, see the next section.
3. **Check** that the record shows *OK* on the host's card. *Update now* re-sends a host's records even if nothing
   changed; *Recheck IP* looks up the address again.

How often the address is looked up is set in Settings, IP detection (10 seconds to once a year, or manual).

## Keep an address current

### From a script or any machine that can run curl

Every host has tokens (the *Tokens* button on its card). A token looks like `abc123.longsecret`.

```sh
# the address KronDNS sees the request coming from
curl -fsS -X POST -H "Authorization: Bearer abc123.longsecret" https://dns.example.com/hook

# or say which address (IPv4 and IPv6 can be given together)
curl -fsS -X POST -H "Authorization: Bearer abc123.longsecret" "https://dns.example.com/hook?ipv4=203.0.113.7&ipv6=2001:db8::7"
```

For a cron job, run it every few minutes. A call with an unchanged address does nothing at the provider.

### From a router (dyndns2)

Most routers have a *Dynamic DNS* page with a "custom" or "dyndns" provider. Enter:

| Field | Value |
| --- | --- |
| Server / update URL | `dns.example.com` (path `/nic/update`, HTTPS if the router supports it) |
| Username | the part of the token before the dot (`abc123`) |
| Password | the part after the dot (`longsecret`) |
| Hostname | the host's name, e.g. `home.example.com` |

KronDNS answers with the standard replies (`good`, `nochg`, `badauth`, `nohost`).

### "Update everything now"

A per-account trigger token (Tokens in the menu) lets a script re-detect and update all or some hosts:

```sh
curl -fsS -X POST -H "Authorization: Bearer <trigger token>" https://dns.example.com/trigger
curl -fsS -X POST -H "Authorization: Bearer <trigger token>" "https://dns.example.com/trigger?hosts=home.example.com,nas.example.com"
```

Records that already show the current address are left alone; ones that failed or are out of date are retried.

## Behind a reverse proxy

Put KronDNS behind a proxy that terminates HTTPS. **Passkeys need HTTPS**, and they use the *public URL* from
Settings, Instance as their identity.

The proxy must forward the `Host` header and the client's address, and KronDNS must be told which proxies to trust,
or every client (and every webhook caller, and every entry in the audit log) shows up as the proxy.

```nginx
server {
    listen 443 ssl;
    server_name dns.example.com;
    # ssl_certificate ...

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

```sh
# in .env (compose) or as an environment variable: the address(es) the proxy connects from
KRONDNS_TRUSTED_PROXIES=127.0.0.1/32
# in Docker the proxy often arrives from the bridge network, e.g.
KRONDNS_TRUSTED_PROXIES=172.16.0.0/12
```

Settings, Instance shows how your current request reaches KronDNS and whether the forwarded address is trusted.
Caddy and Traefik forward the right headers by default; you only need the trusted-proxy setting.

Platforms such as Coolify map ports for you. KronDNS listens on `8080` inside the container, so map your chosen
public port to it (`7439:8080`), or let the platform's proxy reach port 8080.

## Backups and the secret key

- Everything lives in one SQLite file in the `/data` volume (`krondns.db`). Backups are consistent while KronDNS runs,
  compressed, and made nightly at 03:00 if you turned that on (Settings, Backups). One is also made before each update.
- A backup does **not** contain `KRONDNS_SECRET_KEY`. Restoring needs the database backup *and* the same key.
- Restore from the web interface (Settings, Backups). It takes a safety backup first and leaves the database
  untouched if anything is wrong with the file.
- `docker compose exec krondns /krondns backup create` makes one from the command line.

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
| `KRONDNS_TRUSTED_PROXIES` | empty | reverse proxies whose `X-Forwarded-For` / `X-Real-IP` are believed, comma-separated addresses or CIDRs (`10.0.0.0/8,172.16.0.0/12`) |
| `UPDATER_URL`, `UPDATER_SECRET` | set by the compose file | in-app updates; remove the `updater` service to turn them off |

Everything else is set in the web interface.

## Security notes

- Sign-ins are limited per address, per address and account, and per account across addresses; an account that is
  being guessed at is slowed down, never locked. Settings, Instance can add a proof-of-work check to the sign-in
  (it needs no third party; it makes scripted guessing cost work, it does not tell humans from bots).
- Provider credentials are encrypted with `KRONDNS_SECRET_KEY` and never returned by the API.
- Turn on two-factor sign-in or add a passkey under Settings, Security.
- The updater sidecar holds the Docker socket so the app container does not have to. Remove the `updater` service
  from the compose file if you do not want in-app updates.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `unable to open database file` | The data folder is not writable by the container's user (uid 65532). Use a named volume, or `chown 65532:65532` the folder. |
| Every session and audit entry shows the proxy's address | Set `KRONDNS_TRUSTED_PROXIES` and forward `X-Forwarded-For` (see *Behind a reverse proxy*), then sign in again; existing sessions keep the address they were stored with. |
| Passkeys do not work | They need HTTPS, and the *public URL* in Settings, Instance must match the address in the browser. |
| Namecheap: `unreadable answer` | Update to the latest version; older ones could not read Namecheap's reply. Use the domain's **Dynamic DNS password**, not your account password. |
| A host is stuck on *pending* | It has no address yet: push one, or wait for detection / use *Recheck IP*. |
| Credential check fails | The message names the provider's error. For Cloudflare the token needs *Zone Read* and *DNS Edit* on the zone. |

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

GNU Affero General Public License v3.0, see [LICENSE](LICENSE).
