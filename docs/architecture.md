# KronDNS architecture

KronDNS is a single static Go binary (no cgo). The SvelteKit single-page app is compiled to `web/build` and embedded
with `go:embed`. All state lives in one SQLite database in WAL mode.

## Overview

```
                 ┌─────────────────────────── krondns process ───────────────────────────┐
 browser ──────► │ HTTP server ── REST API ──► handlers ──► store (SQLite)               │
                 │      │                                     ▲                         │
 dyndns2 client ►│      ├─ /nic/update (dyndns2) ─┐            │                         │
 webhook caller ►│      ├─ /hook (token) ─────────┼──► ip reporter ──► jobs (deduped)    │
 script ────────►│      └─ /trigger (token) ─────┘            ▲             │            │
                 │                                            │             ▼            │
                 │ scheduler ──► ipdetect (STUN + HTTPS quorum)        job worker        │
                 │                                                 rate limit, backoff   │
                 │ notifier ◄── engine events                               │            │
                 └──────────────────────────────────────────────────────────┼────────────┘
                                                                            ▼
                                                    provider adapters (DNS APIs, dyndns2, custom URL)
```

| Package | Responsibility |
| --- | --- |
| `cmd/krondns` | Wiring, configuration, graceful shutdown, command line entry |
| `cmd/updater` | Sidecar that pulls a new image and recreates the app container |
| `internal/config` | Environment configuration |
| `internal/store` | Database access (sqlc), embedded migrations |
| `internal/server` | HTTP routing, auth, API handlers, SPA and error pages |
| `internal/engine` | IP reporter, job queue and worker |
| `internal/scheduler` | The address detection loop and its interval setting |
| `internal/ipdetect` | STUN and HTTPS echo lookups with a quorum |
| `internal/provider` | Provider adapter interface and implementations |
| `internal/netsafe` | HTTP client that refuses private and loopback targets |
| `internal/notify` | Alerts by email, ntfy and Pushover |
| `internal/auth` | Setup code, TOTP, sign-in captcha |
| `internal/secrets` | AES-256-GCM sealing of secrets, argon2id passwords |
| `internal/backup` | Backups, retention and restore |
| `internal/updates` | Release check against the GitHub releases API |
| `internal/cli` | The `krondns users|hosts|credentials|backup|audit` commands |
| `internal/mail` | SMTP client |
| `internal/version` | Semantic version parsing and comparison |

## How an address becomes a DNS record

1. **Report.** An address arrives from detection, dyndns2, the webhook or the trigger. Every path calls the same
   reporter (`Engine.ReportIP`). Loopback, link-local, multicast and unspecified addresses are refused.
2. **Change detection.** The reporter compares against the host's current address. No change: nothing happens. A
   change updates the host, appends to `ip_history` and records an `ip.changed` event.
3. **Fan-out.** For each enabled record of the host (A for IPv4, AAAA for IPv6) one job is upserted. A partial unique
   index allows at most one open job per record, so an address that flaps collapses into a single job carrying the
   latest value.
4. **Execute.** The worker claims due jobs (expired leases are reclaimed), applies a per-provider rate limit and calls
   the adapter. Success sets `records.applied_value` and records `record.updated`. Retryable failures back off
   exponentially with jitter, honouring `Retry-After`, for up to 8 attempts; permanent failures mark the record
   `error`. A newer address replaces the pending value and skips the old backoff.

Detection runs once per cycle for the whole instance, not once per record, and only when at least one host takes its
address from the server.

## IP detection

STUN (UDP) and several HTTPS echo endpoints are asked in parallel, separately for IPv4 and IPv6, and an address is
accepted only when at least two sources agree. Restrictive networks often block UDP, so the HTTPS path works on its
own. The sources are editable under *Settings, IP detection* and may point to self-hosted endpoints. The detection
client refuses loopback, private and link-local destinations at connect time and never follows redirects.

How often detection runs is a setting: a slider from 10 seconds to 1 year, or manual (Update now, the webhook and
reporting devices still work). `KRONDNS_DETECT_INTERVAL` is only the default until a value is saved. The scheduler
rereads the setting every few seconds, so a change applies at once.

## Push endpoints

- `GET /nic/update` speaks dyndns2: Basic auth with the token's prefix and secret, replies `good`, `nochg`,
  `badauth`, `nohost`.
- `/hook` takes a host token as a Bearer header (preferred) or in the path (`/hook/<token>`), with optional `ip`,
  `ipv4` and `ipv6` parameters.
- `/trigger` takes a per-account token and re-detects and syncs all hosts the account may edit, or the ones named in
  `?hosts=`. Records that already show the current address are not sent again (`Engine.SyncHost`); failed or outdated
  ones are.

Without an explicit address the caller's address is used. Failed attempts are rate limited per source address.

## Providers

An adapter implements `Updater` (`Update`, `Verify`) and, when it can find the zone itself, `ZoneResolver`. Adding a
provider is one file plus its test: `register(Kind{...}, factory)`. The credential dialog, validation and command
line read the registry, including an optional help text with a link to the provider's own page, and optional fields.

| Provider | Credential | Behaviour |
| --- | --- | --- |
| Cloudflare | API token | finds the zone, then creates or patches the record only when value or TTL differ; the proxied flag is left alone |
| DigitalOcean | API token | lists, then updates or creates; an unchanged record is not written |
| Gandi | personal access token | LiveDNS `PUT` replaces the record set |
| deSEC | API token | bulk `PATCH` upserts; the TTL is raised to the zone's minimum |
| Porkbun | API key and secret | looks the record up, then creates or edits; the domain needs API access switched on |
| IONOS | API key (`prefix.secret`) | IONOS DNS API: finds the zone, rewrites a record only when address, TTL or disabled flag differ; TTL at least 60 |
| IONOS Dynamic DNS | the `updateUrl` IONOS issues | calls that address with `ipv4=` or `ipv6=`; IONOS updates every domain enabled there, so the record name is not sent. Limited to `https://*.api.hosting.ionos.com` |
| Namecheap | domain and its Dynamic DNS password | A records only |
| Strato | DynDNS user and password | dyndns2 |
| DuckDNS | token | A records only |
| Any dyndns2 service | update address, user, password | No-IP, Dynu, DynDNS, FreeDNS, Hurricane Electric and others |
| Custom URL | an address with `{ip}`, `{hostname}`, `{type}` | any 2xx is success; the address may contain a key, so it is stored encrypted and never shown in errors |

Errors are classified once (`rest.go`): 429 and 5xx are retried, other 4xx are final, and the provider's own message
is kept. Adapters that need a zone find it from the account (longest matching zone) or from the credential's domain
field, which may list several domains separated by commas. Wildcard names (`*.example.com`) belong to the zone of
`example.com` and are sent to the adapter as the relative name `*`.

Providers whose address a user types (generic dyndns2, custom URL) go through `internal/netsafe`: no redirects, and no
connections to loopback, private or link-local addresses (including cloud metadata) unless the operator sets
`KRONDNS_ALLOW_PRIVATE_TARGETS=true`.

## Accounts, sharing and access

- **First run.** While no user exists, startup generates a single-use `XXXX-XXXX` setup code (in memory only) and
  prints it as a banner; `install.sh` reads it from the log. Entering it gives a 30-minute setup cookie. Five wrong
  attempts rotate the code. Once the first admin exists the setup endpoints refuse.
- **Accounts.** Admins create accounts directly or send invites. An invite link works once, expires after 7 days, can
  be locked to an email address and carries a role. Deleting a user removes their hosts, records, tokens and
  sessions; the last admin cannot be deleted or demoted.
- **Sharing.** A host has one owner and can be shared as **viewer** (see the host, its records, status and history) or
  **editor** (also update it and manage its push tokens). Only the owner deletes it, changes its records and decides
  who it is shared with. Being an admin gives no access to other people's hosts. Every handler asks
  `needHost(user, id, minimum)`: a host you cannot see answers 404, so ids reveal nothing; a viewer who tries more
  gets 403. Lists use the same rule through SQL fragments, so paging, search, dashboard counts and "Update all now"
  agree with it.

## Security

- **Passwords:** argon2id. Only length is enforced; the strength meter (zxcvbn-ts) is guidance, because forced
  composition rules push people towards predictable passwords.
- **Sessions:** a random cookie value of which only the SHA-256 is stored; `HttpOnly`, `SameSite=Lax`, `Secure` over
  HTTPS. State-changing requests must be same-origin, so the reverse proxy must forward `Host`.
- **Secrets:** provider credentials, the SMTP password, TOTP secrets and alert channel settings are sealed with
  AES-256-GCM under `KRONDNS_SECRET_KEY`, each bound to its purpose. The key never touches the database or a backup.
- **Push tokens:** `prefix.secret`. The prefix is an indexed lookup key; only `sha256(secret)` is stored and compared
  in constant time.
- **Two-factor sign-in:** RFC 6238 TOTP (HMAC-SHA1, 6 digits, 30 s, one step of skew), checked against the RFC test
  vectors. A code is accepted once. Ten single-use recovery codes are stored as hashes. A correct password on an
  account with two-factor yields a five-minute ticket, not a session.
- **Passkeys:** WebAuthn through `go-webauthn`, as discoverable credentials with user verification, so a passkey is
  a complete sign-in. The relying party ID and origin come from the instance's public URL, never from the request.
- **Sign-in protection** runs before the password hash: hard limits per address and per address and name; a growing
  minimum spacing between checks for a name that is being guessed at from anywhere (never a lockout); an optional
  proof-of-work captcha in the ALTCHA scheme, asked always or only when the counters look like guessing. Unknown
  names are checked against a dummy hash so timing reveals nothing.
- **Reverse proxies:** `X-Forwarded-For` and `X-Real-IP` are read only when the TCP peer is in
  `KRONDNS_TRUSTED_PROXIES`. The header is walked from the right and the first address that is not itself a trusted
  proxy is the client, so an address a client adds is never believed.

## Audit log

`audit_log` records when, who (the name is copied in, so it still reads after the account is deleted), the action
(`host.share`, `user.role`, `auth.login_failed` and so on), the target, the host when there is one, a small JSON
detail and the source address (`cli` for the command line). Entries are only ever added; the retention setting
(default 365 days, or forever) is the only thing that removes them. Secrets never go in: no passwords or codes, only
names, roles and token prefixes. Admins read the whole log, with search and CSV export (formula-like values are
defused); everyone who can see a host sees that host's history.

## Alerts

The engine reports every event through `Engine.OnEvent`. The notifier queues them without ever blocking the engine,
applies each user's choices and sends one grouped message per user after 20 seconds. Alert kinds: an update that gave
up, an address change, and an address that changed N times within H hours. At most 10 messages per user per hour.
Channels are email (through the instance's SMTP settings), ntfy and Pushover, up to five per user. What was already
alerted about is kept in `alert_state`, so a restart does not repeat a recent alert.

## Backups

A backup is a `VACUUM INTO` snapshot (consistent while the server runs), gzipped, with a JSON manifest holding the
version, checksum, migrations and a fingerprint of the master key. Files are written with mode 0600 to
`KRONDNS_BACKUP_DIR`. Automatic backups run daily at 03:00 when enabled and keep the last N; manual, uploaded,
`pre-restore` and `pre-update` backups are only removed by hand.

Restore validates the file (gzip, integrity check, KronDNS tables, no newer migrations, checksum), takes a
`pre-restore` backup, then copies every table in one transaction. Older backups work: missing columns take their
defaults and migrations run afterwards. A failed restore leaves the database untouched.

## Install and update

- **Install.** `install.sh`, attached to every release, checks for Docker and the compose plugin, downloads
  `docker-compose.yml` from the release and verifies it against `SHA256SUMS`, generates `.env` secrets once (never
  overwritten), then pulls and starts the stack. Images are published to `ghcr.io/peltonapp/krondns` for amd64 and
  arm64 and signed with cosign.
- **Release check.** `internal/updates` asks the GitHub releases API for the latest stable release; only the version
  number is requested. Development builds (`0.0.0-indev`) are never offered an update.
- **In-app update.** The app container never touches the Docker socket. The `updater` sidecar holds it and exposes
  one authenticated call, `POST /update {"tag": "vX.Y.Z"}`, reachable only on the compose network. The app accepts
  only the tag its last check found, takes a `pre-update` backup, then relays the sidecar's progress: it pulls only
  the configured image, writes `KRONDNS_TAG` to `.env` and runs `docker compose up -d --no-deps krondns`. The page
  polls until the new version answers, then reloads. Remove the `updater` service to turn in-app updates off.

## Command line

`krondns users|hosts|credentials|backup|audit` runs against the same database and key as the server, so
`docker compose exec krondns krondns hosts list` works while the server runs. Commands with rules (creating a user, a
credential or a host, syncing) call the server's own API in-process through `server.LocalClient`, acting as a user
through an unexported context key that nothing from the network can set. Validation, limits and ownership are
therefore exactly the web interface's. Direct database access is limited to what the API deliberately lacks
(`users reset-password`, `users reset-2fa`) and to backups.

## Web interface

- **Lists** page, sort and search on the server. Every list endpoint takes `page`, `size` (1 to 100), `sort`, `q` and
  `ids=1`, and answers `{items, total, page, size}`. `internal/server/listing.go` maps sort keys to fixed `ORDER BY`
  clauses and turns search words and `key:value` filters into placeholders, never string-built SQL. `ids=1` returns
  every matching id, which powers "Select all" and Shift-click ranges across pages.
- **Live status:** list pages poll every few seconds and ignore answers older than the latest request.
- **Themes:** auto, light and dark, saved per account and mirrored in the browser so the first paint is right.
- **Style:** tactile but flat. Solid colours, a hard bottom edge on buttons and cards that collapses on press, neutral
  shadows only. Fonts are self-hosted through `@fontsource`; nothing loads from a CDN. Confirmations use native
  `<dialog>` modals, never `alert` or `confirm`.
- **Errors:** SPA routes use `+error.svelte`; the Go server renders a self-contained HTML page (or JSON for `/api/`
  and non-browser clients) and turns panics into the 500 page.

## Schema

`internal/store/migrations/` is the source of truth. Migrations are additive and upgrade existing databases in place;
a released migration is never edited.

```
users ─┬─< sessions, user_totp, passkeys, notification_channels
       ├─< providers ───────────────┐
       ├─< hosts ─┬─< host_tokens   │
       │          ├─< host_members  │
       │          ├─< ip_history    │
       │          └─< records >─────┘ (records.provider_id → providers)
       │                 └─< jobs      (at most one open per record)
       ├─< events
       └─< audit_log
```

## Planned

- Drift checks: compare what the authoritative nameserver serves with the applied value and correct it.
  `internal/drift` already performs the lookup; it is not scheduled yet.
- Live updates over server-sent events instead of polling.
- OAuth sign-in to Cloudflare in place of the prefilled token link.
