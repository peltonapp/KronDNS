<p align="center">
  <img src="docs/assets/wordmark.svg" alt="KronDNS" width="520">
</p>

<p align="center">
  <strong>Self-hosted dynamic DNS for more than one machine and more than one person.</strong>
</p>

<p align="center">
  KronDNS finds your public address, or receives it from a router or a script,<br>
  and keeps your DNS records at your provider up to date.
</p>

<p align="center">
  <a href="LICENSE"><img alt="License: AGPL-3.0" src="https://img.shields.io/badge/license-AGPL--3.0-2f6fed"></a>
  <img alt="Go 1.26" src="https://img.shields.io/badge/go-1.26-00add8?logo=go&logoColor=white">
  <img alt="Svelte 5" src="https://img.shields.io/badge/svelte-5-ff3e00?logo=svelte&logoColor=white">
  <img alt="SQLite" src="https://img.shields.io/badge/storage-sqlite-003b57?logo=sqlite&logoColor=white">
  <img alt="Docker: amd64 and arm64" src="https://img.shields.io/badge/docker-amd64%20%7C%20arm64-2496ed?logo=docker&logoColor=white">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#first-steps">First steps</a> ·
  <a href="#keep-an-address-current">Routers and scripts</a> ·
  <a href="#providers">Providers</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#troubleshooting">Troubleshooting</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/dashboard-dark.png">
    <img alt="The KronDNS dashboard: current addresses, record health, updates per day and recent activity" src="docs/screenshots/dashboard-light.png" width="900">
  </picture>
</p>

## Why KronDNS

Most dynamic DNS clients update one name from one machine. KronDNS is a small server you run once that keeps
**all** your names current, wherever their addresses come from, and lets other people manage their own hosts on the
same instance.

- **One binary, no dependencies.** A single static Go binary with the web interface built in, and one SQLite file
  for storage. Runs in Docker on amd64 and arm64, or straight from the binary.
- **Addresses from anywhere.** The server detects its own public IPv4 and IPv6 (several independent echo services and
  STUN, trusted only when they agree), or routers and scripts report theirs over a webhook or the dyndns2 protocol
  routers already speak.
- **Only real changes.** A record is written only when its address actually changed, so polling every minute costs
  your provider nothing.
- **Built for sharing.** Accounts with roles, invites by link or email, and hosts shared as *viewer* or *editor*.
  Every change lands in an audit log.
- **Secure by default.** Credentials encrypted at rest, two-factor sign-in and passkeys, sign-in protection that
  slows guessing down without locking you out, and a container that does not run as root.

## Features

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>Hosts and records</h3>
      A, AAAA, or both, for names like <code>home.example.com</code> and wildcards like <code>*.lab.example.com</code>.
      Update now, recheck the address, see each record's status and history.
    </td>
    <td width="50%" valign="top">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/hosts-dark.png">
        <img alt="The hosts list with records, providers and status" src="docs/screenshots/hosts-light.png">
      </picture>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <img alt="The add host dialog: domain, address source, provider and record types" src="docs/screenshots/add-host.png">
    </td>
    <td width="50%" valign="top">
      <h3>Two ways to get an address</h3>
      <b>This server</b>: KronDNS detects the public address of the machine it runs on.<br>
      <b>A device</b>: a router or script reports its address with a token, so one KronDNS can serve your home,
      your office and a VPS at the same time.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>Audit log</h3>
      Who did what and when: sign-ins, host and account changes, sharing, credentials, settings, backups and updates.
      Searchable, filterable per host, exportable as CSV, with a retention period you choose.
    </td>
    <td width="50%" valign="top">
      <img alt="The audit log" src="docs/screenshots/audit.png">
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <img alt="Settings: appearance, profile and the other tabs" src="docs/screenshots/settings.png">
    </td>
    <td width="50%" valign="top">
      <h3>Everything in the browser</h3>
      Light and dark themes, alerts by email, <a href="https://ntfy.sh">ntfy</a> or Pushover, nightly backups with
      restore, in-app updates, and a first-run wizard. Works on a phone as well as a desktop.
    </td>
  </tr>
</table>

Also included: a command line for everything the web interface does, a per-account trigger to update all hosts from
a script, several domains per credential, and backups made automatically before every update.

## Quick start

You need a machine with Docker and the compose plugin, and an account at a [supported DNS provider](#providers).

### Option 1: the installer (recommended)

```sh
curl -fsSL https://github.com/peltonapp/KronDNS/releases/latest/download/install.sh | sudo bash
```

The installer downloads `docker-compose.yml` and checks it against the release checksums, writes a `.env` with fresh
secrets to `/opt/krondns`, starts KronDNS and prints the one-time setup code. Pick another folder or port with
`... | sudo bash -s -- --dir /srv/krondns --port 7439`.

### Option 2: Docker, built from source

```sh
git clone https://github.com/peltonapp/KronDNS.git && cd KronDNS
echo "KRONDNS_SECRET_KEY=$(openssl rand -base64 32)" > krondns.env   # keep this file safe
docker build -t krondns .
docker run -d --name krondns --restart unless-stopped \
  -p 8080:8080 -v krondns-data:/data --env-file krondns.env krondns
docker logs krondns 2>&1 | grep 'SETUP CODE'
```

<details>
<summary>Bind mounts and other ports</summary>

Use a **named volume** as above. With a bind mount such as `-v /srv/krondns:/data`, the folder must be writable by
the container's user, which is not root: `chown 65532:65532 /srv/krondns`.

To serve on another port, change the left side of `-p` (`-p 7439:8080`). KronDNS keeps listening on 8080 inside the
container.

</details>

### Option 3: the binary

```sh
make build                                   # needs Go 1.26 and Node 22
export KRONDNS_SECRET_KEY="$(openssl rand -base64 32)"
KRONDNS_DB=/var/lib/krondns/krondns.db KRONDNS_ADDR=:8080 ./bin/krondns
```

### Finish the setup

Open `http://<your-server>:8080`, enter the setup code from the log and follow the wizard: your account, the instance
name, its public URL, and optionally email and backups.

> [!IMPORTANT]
> **Back up `KRONDNS_SECRET_KEY`.** It encrypts your provider credentials and is deliberately left out of every
> backup. Without it, a restored database cannot use them. Keep a copy somewhere other than the server.

## First steps

1. **Add a credential** under *Credentials*. Pick your provider and paste its API token or password; KronDNS checks it
   before saving. For Cloudflare, the dialog opens Cloudflare's token page with the two permissions it needs
   (*Zone / Zone / Read* and *Zone / DNS / Edit*) already selected. Secrets are stored encrypted and never shown
   again.
2. **Add a host** under *Hosts*: the domain, the credential, the record types, and where the address comes from:
   - **This server**, when KronDNS runs at the place whose address you want to publish.
   - **A device**, when a router, a script or another machine reports it. You get a token for it, see below.
3. **Check** that the records show *Ok* on the host's card.

How often the server looks up its own address is set under *Settings, IP detection*: anywhere from every 10 seconds
to once a year, or only on demand.

## Keep an address current

### From a script, or anything that can run curl

Each host has tokens (the *Tokens* button on its card). A token looks like `abc123.longsecret`.

```sh
# publish the address the request comes from
curl -fsS -X POST -H "Authorization: Bearer abc123.longsecret" https://dns.example.com/hook

# or name the addresses yourself (IPv4 and IPv6 together is fine)
curl -fsS -X POST -H "Authorization: Bearer abc123.longsecret" \
  "https://dns.example.com/hook?ipv4=203.0.113.7&ipv6=2001:db8::7"
```

Run it from cron every few minutes. A call with an unchanged address does nothing at the provider.

### From a router (dyndns2)

Most routers have a *Dynamic DNS* page with a "custom" or "dyndns" option. Enter:

| Field | Value |
| --- | --- |
| Server / update URL | `dns.example.com` (path `/nic/update`, HTTPS if the router supports it) |
| Username | the part of the token before the dot (`abc123`) |
| Password | the part after the dot (`longsecret`) |
| Hostname | the host's name, e.g. `home.example.com` |

KronDNS answers with the standard dyndns2 replies (`good`, `nochg`, `badauth`, `nohost`).

### Update everything at once

A per-account trigger token (*Tokens* in the menu) lets a script re-detect and update all hosts, or some of them:

```sh
curl -fsS -X POST -H "Authorization: Bearer <trigger token>" https://dns.example.com/trigger
curl -fsS -X POST -H "Authorization: Bearer <trigger token>" \
  "https://dns.example.com/trigger?hosts=home.example.com,nas.example.com"
```

Records that already show the current address are left alone; failed or outdated ones are retried.

## Providers

| Provider | Notes |
| --- | --- |
| Cloudflare | API token with *Zone Read* and *DNS Edit* |
| DigitalOcean | API token |
| Gandi | personal access token |
| deSEC | API token |
| Porkbun | API key and secret key, with API access turned on for the domain |
| IONOS | DNS API key, or its Dynamic DNS update address |
| Namecheap | the domain's Dynamic DNS password (not the account password) |
| Strato | DynDNS user name and password |
| DuckDNS | account token |
| Any dyndns2 service | No-IP, Dynu, DynDNS, FreeDNS, Hurricane Electric and others |
| Custom URL | any update URL, with `{hostname}` and `{ip}` filled in |

A new provider is a single file in [`internal/provider`](internal/provider).

## Configuration

Almost everything is configured in the web interface. The environment only holds what the server needs to start:

| Variable | Default | Description |
| --- | --- | --- |
| `KRONDNS_SECRET_KEY` | required | base64 key of 32 bytes (`openssl rand -base64 32`) |
| `KRONDNS_ADDR` | `:8080` | listen address. The image takes its default from the build argument `PORT` (`docker build --build-arg PORT=7439 .`), which also sets `EXPOSE` and the health check |
| `KRONDNS_DB` | `krondns.db` | SQLite file (`/data/krondns.db` in the image) |
| `KRONDNS_BACKUP_DIR` | `backups/` beside the database | where backups are written |
| `KRONDNS_DETECT_INTERVAL` | `60s` | default address check interval; *Settings, IP detection* overrides it |
| `KRONDNS_ALLOW_PRIVATE_TARGETS` | `false` | let dyndns2 and custom URL providers reach private network addresses |
| `KRONDNS_TRUSTED_PROXIES` | empty | reverse proxies whose `X-Forwarded-For` / `X-Real-IP` are trusted, as addresses or CIDRs (`10.0.0.0/8,172.16.0.0/12`) |
| `UPDATER_URL`, `UPDATER_SECRET` | set by the compose file | in-app updates; remove the `updater` service to turn them off |

<details>
<summary><b>Behind a reverse proxy</b></summary>

Put KronDNS behind a proxy that terminates HTTPS. **Passkeys need HTTPS** and use the *public URL* from
*Settings, Instance* as their identity.

The proxy must forward the `Host` header and the client's address, and KronDNS must be told which proxies to trust.
Otherwise every visitor, webhook caller and audit log entry shows up as the proxy.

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

*Settings, Instance* shows how your current request reaches KronDNS and whether the forwarded address is trusted.
Caddy and Traefik forward the right headers by default, so you only need the trusted proxy setting.

Platforms such as Coolify map ports for you. KronDNS listens on `8080` inside the container, so map your public port
to it (`7439:8080`) or let the platform's proxy reach port 8080.

</details>

<details>
<summary><b>Backups and restore</b></summary>

- Everything lives in one SQLite file in the `/data` volume (`krondns.db`). Backups are consistent while KronDNS
  runs, compressed, and made nightly at 03:00 once turned on under *Settings, Backups*. One is also made before every
  update.
- A backup does **not** contain `KRONDNS_SECRET_KEY`. Restoring needs the backup *and* the same key.
- Restore from *Settings, Backups*. KronDNS takes a safety backup first and leaves the database untouched if anything
  is wrong with the file.
- From the command line: `docker compose exec krondns /krondns backup create`.

</details>

<details>
<summary><b>Command line</b></summary>

The same binary is the command line, and it works on the same database while the server runs:

```sh
docker compose exec krondns /krondns users list
docker compose exec krondns /krondns users reset-password sam
docker compose exec krondns /krondns hosts add home.example.com --credential main --mode push
docker compose exec krondns /krondns hosts list status:error
docker compose exec krondns /krondns hosts share home.example.com jordan viewer
docker compose exec krondns /krondns audit list action:host
docker compose exec krondns /krondns backup create
```

`/krondns users|hosts|credentials|backup|audit` lists what each command can do, and every list takes `--json`.
Destructive commands need `--yes`. `users reset-2fa` turns off two-factor sign-in for someone who lost their phone.

</details>

<details>
<summary><b>Updating</b></summary>

Admins see new releases under *Settings, About* and can update from there. The `updater` sidecar holds the Docker
socket, so the app container never does; it pulls the new image, backs up the database and restarts KronDNS. For a
compose install you can also run `docker compose pull && docker compose up -d`.

Releases follow [Semantic Versioning](https://semver.org), and images are signed with cosign.

</details>

## Security

- Sign-ins are limited per address, per address and account, and per account across addresses. An account that is
  being guessed at is slowed down, never locked. An optional proof-of-work check (no third party involved) makes
  scripted guessing expensive.
- Provider credentials are encrypted with `KRONDNS_SECRET_KEY` and never returned by the API.
- Two-factor sign-in with an authenticator app and recovery codes, and passkeys, under *Settings, Security*.
- The container runs as an unprivileged user. The Docker socket is only mounted into the optional updater sidecar.

Found a vulnerability? Please report it privately through
[GitHub security advisories](https://github.com/peltonapp/KronDNS/security/advisories/new) rather than in a public
issue.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `unable to open database file` | The data folder is not writable by the container's user (uid 65532). Use a named volume, or `chown 65532:65532` the folder. |
| Every session and audit entry shows the proxy's address | Set `KRONDNS_TRUSTED_PROXIES` and forward `X-Forwarded-For` (see *Behind a reverse proxy*), then sign in again. Existing sessions keep the address they were stored with. |
| Passkeys do not work | They need HTTPS, and the *public URL* in *Settings, Instance* must match the address in the browser. |
| Namecheap: `unreadable answer` | Update to the latest version, and use the domain's **Dynamic DNS password**, not your account password. |
| A host is stuck on *pending* | It has no address yet: push one, wait for detection, or use *Recheck IP*. |
| A credential check fails | The message includes the provider's error. For Cloudflare, the token needs *Zone Read* and *DNS Edit* on the zone. |

## Development

```sh
make build    # the web interface, then the binary
make run
make test     # go test ./...
cd web && npm run check && npm test
```

Go 1.26 and SvelteKit with Svelte 5. [docs/architecture.md](docs/architecture.md) explains how the pieces fit
together, [RELEASING.md](RELEASING.md) covers cutting a release, and [CHANGELOG.md](CHANGELOG.md) lists what changed.

KronDNS is the successor to [CronDNS](https://github.com/TRC-Loop/CronDNS).

## License

[GNU Affero General Public License v3.0](LICENSE).
