# KronDNS architecture

Single static Go binary (no cgo). The SvelteKit SPA is compiled to `web/build` and embedded with `go:embed`. State lives in SQLite (WAL); PostgreSQL is the planned multi-instance backend.

## Components

```
                 ┌──────────────────────── krondns process ────────────────────────┐
 browser ──────► │ HTTP server ── REST API ──► services ──► store (SQLite/PG)      │
   ▲  SSE        │      │  └─ /events (SSE) ◄── event bus ◄─────────┤               │
   └─────────────│      │                                           │               │
 dyndns2 client ►│      ├─ /nic/update (dyndns2) ─┐                 │               │
 webhook caller ►│      └─ /hook/{prefix}.{secret}┴► ip reporter ───┤               │
 agent ─────────►│                                                  ▼               │
                 │ scheduler ─► ipdetect (STUN + HTTPS quorum) ► ip reporter        │
                 │    │                                      │ change only          │
                 │    ├─ drift checker (authoritative NS)    ▼                      │
                 │    └─ job worker ◄── jobs (deduped) ◄── fan-out per record      │
                 │            │ per-provider rate limit + backoff                   │
                 └────────────┼─────────────────────────────────────────────────────┘
                              ▼
                      provider adapters (registrar / DNS APIs, custom URL)
```

| Package | Responsibility |
|---|---|
| `cmd/krondns` | Wiring, config, graceful shutdown |
| `internal/config` | Environment configuration |
| `internal/store` | DB access, embedded migrations |
| `internal/server` | HTTP routing, auth middleware, SPA fallback |
| `internal/events` | Event log + in-process fan-out to SSE subscribers |
| `internal/scheduler` | Long-running in-process loops (detect, drift, job worker) |
| `internal/ipdetect` | STUN + several HTTPS echo endpoints, quorum |
| `internal/provider` | Adapter interface and implementations |
| `internal/secrets` | AEAD encryption of provider credentials, key rotation |

## Data flow

1. **Report.** An address arrives from detection, dyndns2, webhook, or agent. All paths call the same *ip reporter*.
2. **Change detection.** The reporter compares against `hosts.ipv4/ipv6`. No change: stop (record `last seen` only). Change: update the host, append `ip_history`, emit `ip.changed`.
3. **Fan-out.** For each enabled record of the host, upsert one job. The partial unique index `jobs_one_open_per_record` guarantees at most one open job per record, so rapid flapping collapses into a single job with the latest `desired` value.
4. **Execute.** The worker claims due jobs, respects the provider's rate limit, calls the adapter, then sets `records.applied_value` and emits `record.updated`. Failures back off exponentially (`run_after`) and mark the record `error` after the retry budget.
5. **Drift check.** Periodically, query the authoritative nameserver for each record. A mismatch with `applied_value` sets `status = drifted`, writes `drift_checks`, and enqueues a corrective job.

IP detection runs **once per cycle per host**, not once per record.

## IP detection

STUN (UDP) and several HTTPS echo endpoints run in parallel. An address is accepted when a quorum agrees, separately for IPv4 and IPv6. STUN is optional in the sense that restrictive networks block UDP, so the HTTPS path must work alone. The echo endpoint list is configurable and may point to self-hosted endpoints.

## Scheduling and multi-instance

The scheduler is a set of long-running goroutines in the process, with no cron.

- **SQLite (single instance):** straightforward.
- **PostgreSQL (multi-instance):** jobs are claimed with `SELECT ... FOR UPDATE SKIP LOCKED` and `locked_by/locked_until` leases. Detection and drift loops run on one elected instance via a Postgres advisory lock, otherwise every instance would detect and fan out. `LISTEN/NOTIFY` replaces polling and carries events between instances.
- The queue and event bus sit behind interfaces from the start so the Postgres implementations are drop-in. SQLite has no `SKIP LOCKED`, so its claim is a single `UPDATE ... RETURNING` inside the sole writer connection.

## Live status (SSE)

`GET /api/events` with cookie-session auth. Each event carries `events.id` as the SSE `id`, so reconnects resume via `Last-Event-ID` by replaying rows after that id. A heartbeat comment is sent periodically to keep proxies from closing the stream. HTTP/2 avoids the per-origin connection limit of HTTP/1.1.

## Security

- **Passwords:** argon2id (PHC string in `users.password_hash`).
- **Sessions:** random cookie value, only its SHA-256 stored; `HttpOnly`, `Secure`, `SameSite=Lax`.
- **Provider credentials:** AES-GCM or XChaCha20-Poly1305, stored as `nonce || ciphertext` with a `key_id` for master-key rotation. The master key comes from `KRONDNS_SECRET_KEY`, never the database.
- **Push tokens:** format `prefix.secret`. `prefix` is a public lookup key (indexed); only `sha256(secret)` is stored, and comparison is constant-time. Tokens are rotatable and revocable. dyndns2 accepts the same token as the password.
- **Custom URLs (SSRF):** resolve first, then connect to the resolved IP, rejecting loopback, link-local, private, and metadata ranges. Re-validate on redirects. Validating the hostname string alone is not enough (DNS rebinding).
- **Public endpoints:** `/nic/update` and `/hook/...` are rate-limited per source and per token.

## Schema

See `internal/store/migrations/0001_init.sql` (source of truth).

```
users ─┬─< sessions
       ├─< providers ──────────────┐
       ├─< hosts ─┬─< host_tokens  │
       │          ├─< ip_history   │
       │          └─< records >────┘ (records.provider_id → providers)
       │                 ├─< jobs          (≤1 open per record)
       │                 └─< drift_checks
       └─< events
```

## Open items

- Per-provider rate-limit values and backoff curve.
- Provider adapter interface (list/upsert record, error classification: retryable vs permanent).
- Agent protocol (likely a thin client calling the webhook endpoint).
- PostgreSQL migration dialect handling (separate migration directories vs. a shared subset).

## Install and update

- **Install:** `install.sh` (served from your own host, also attached to each release) checks for Docker and the compose plugin, downloads `docker-compose.yml` from the release and verifies it against `SHA256SUMS`, generates `.env` secrets once (never overwritten), then pulls and starts the stack. Docker Compose and plain `docker run` use the same images (`ghcr.io/peltonapp/krondns`).
- **In-app update (admin only):** the app container never touches the Docker socket. The `updater` sidecar (`cmd/updater`) holds it and exposes one authenticated call, `POST /update {"tag": "vX.Y.Z"}`, reachable only on the compose network. It pulls only the configured image, streams per-layer pull progress as NDJSON (`pull` → `recreate` → `done`/`error`), writes `KRONDNS_TAG` to `.env`, and runs `docker compose up -d --no-deps krondns`. The app relays those events to the settings page over SSE; once `/healthz` answers again on the new version, the page reloads.
- **Not covered yet:** the app-side endpoint and settings UI (need auth and roles first), image signature verification in the updater (images are cosign-signed in CI, but the updater trusts GHCR over TLS for now), and updating the updater itself.
- Remove the `updater` service from the compose file to disable in-app updates entirely.

## UI rules

Tactile but flat: solid colors, a hard bottom "lip" on buttons and cards that collapses on press, neutral shadows only. No glow, no blue-to-purple gradients. Fonts are self-hosted via `@fontsource` (bundled by Vite, no CDN). The Record K logo is always the 7-row version, at every size, and animates as the loader. Errors: SPA routes use `+error.svelte`; the Go server renders a self-contained HTML page (or JSON for `/api/` and non-browser clients) and turns panics into the 500 page.

## Auth and first-run setup

- **Setup code:** while no user exists, startup generates a random single-use `XXXX-XXXX` code (in memory only) and logs it; `install.sh` prints it. Entering it in the wizard yields a 30-minute setup cookie. Five wrong attempts rotate the code. Once the admin exists the gate is closed and the setup endpoints refuse.
- **Wizard:** one question per step in a fixed-size card with slide transitions (reduced motion disables them). Steps: code, username, display name, email, password, Gravatar (only if an email was given), instance name, public URL, signup policy, email yes/no (then server, login, sender only if yes), IP echo endpoints, STUN servers, update checks, review. Ctrl/Cmd+Enter advances in the multi-line steps.
- **Sessions:** random cookie value, only its SHA-256 stored, `HttpOnly`, `SameSite=Lax`, `Secure` over HTTPS. Login is rate limited per IP+username and per IP, and unknown usernames cost the same as wrong passwords. State-changing requests must come from the same origin (the reverse proxy must forward `Host`). Behind a proxy all clients share one IP for rate limiting until trusted-proxy headers are supported.
- **Gravatar:** opt-in per user, fetched and cached by the server (24 h, negative results cached), so browsers never contact gravatar.com. Only the server IP and the SHA-256 of the email leave.
- **Settings:** instance-wide key/value rows in `settings`; the SMTP password is sealed with AES-256-GCM (`internal/secrets`, bound to its purpose).
- **App shell:** a sidebar (Tabler icons, imported per icon) with a drawer on small screens. **Settings** is a full-width page with tabs (Profile, Security, and Instance for admins) and sections with the description on the left and controls on the right: profile (display name, email, Gravatar toggle), password change (signs out other devices), and for admins the instance name, public URL, signup mode and update check. Editing SMTP and IP sources after setup is not built yet.
- **Not built yet:** invites (table exists), SMTP sending, password reset, user management.

## DNS engine (built)

- **Providers:** `internal/provider` defines `Updater` (`Update`, `Verify`) and classifies errors as retryable or permanent. Cloudflare is implemented: it finds the zone, then creates or PATCHes the record only when the value or TTL differs (the proxied flag is left alone). Credentials are verified against the provider before they are stored, encrypted with AES-GCM bound to `provider:<kind>`, and never returned by the API. `KRONDNS_CLOUDFLARE_API` overrides the API root (proxies, tests). Strato and Namecheap are not implemented yet.
- **Reporter:** every source (detection, dyndns2, webhook) calls `ReportIP`. An unchanged address does nothing. A change updates the host, appends `ip_history`, and upserts one job per matching record (A for IPv4, AAAA for IPv6). Loopback, link-local, multicast and unspecified addresses are rejected.
- **Worker:** claims due jobs (expired leases are reclaimed), applies a per-provider rate limit, and calls the adapter. Retryable failures back off exponentially with jitter (honouring `Retry-After`) for up to 8 attempts; permanent failures mark the record `error`. A new address replaces the pending value and skips the old backoff. If the desired value changes while a job runs, it is re-queued.
- **Detection:** `RunDetect` runs once per cycle (`KRONDNS_DETECT_INTERVAL`, default 60s, min 15s) and only if a detect-mode host exists. It asks the configured HTTPS echo endpoints and STUN servers per address family and accepts an address only when at least two sources agree. The HTTP client refuses loopback, private and link-local destinations at connect time and never follows redirects.
- **Push endpoints:** `GET /nic/update` (dyndns2, Basic auth with token prefix and secret; replies `good`, `nochg`, `badauth`, `nohost`) and `/hook` (Bearer header preferred, or `/hook/<token>`). Failed attempts are rate limited per IP. Without an explicit address the caller's address is used, which behind a reverse proxy is the proxy's, so clients should send it explicitly.
- **Not built yet:** drift checks (the `drift` package exists but is not scheduled), live updates over SSE (the UI polls every 5 s), Strato and Namecheap adapters, a custom-URL provider.

## Current state (users, sessions, hosts, dashboard)

- **Setup:** the first-run code is printed as a banner in the console (plain ASCII, with arrows) and `install.sh` greps `SETUP CODE:` from the log. The wizard filters input as you type (the code gets its dash automatically; usernames are `a-z`, `0-9`, `_` only). There is no signup-mode setting: an admin can always invite or create users.
- **Users (admin):** create accounts with a password, or create an invite. An invite link works once, expires after 7 days, can be locked to an email address, and carries a role. If email is set up, it can be sent; otherwise (or if sending fails) the link is shown once to copy. Accepting an invite shows the welcome animation. Deleting a user removes their hosts, records, tokens and sessions; the last admin cannot be deleted or demoted.
- **Sessions:** each session has a public id, device and IP. Users can sign out one device, all others, or everywhere. Changing the password signs out the others. Passkeys and TOTP are planned, not built.
- **Email:** `internal/mail` speaks SMTP with STARTTLS, implicit TLS or none, refuses header injection, and never falls back from STARTTLS to plaintext. The SMTP password is stored encrypted.
- **Hosts:** a host is a domain. Adding one takes the domain, where the address comes from (this server detects it, or a device pushes it), a provider and a stored credential (credentials can be created in a popup), and the record types. The zone is looked up through the provider (Cloudflare tries the name and each parent), and the host and its records are created in one transaction. Push hosts get a token shown once.
- **IP detection sources** are editable in Settings → Instance, with a plain-language explanation of echo endpoints, STUN and the two-source rule.
- **Dashboard:** current IPv4 and IPv6, host and record counts, 24-hour updates and failures, a 14-day chart and the activity feed, all scoped to the signed-in user.
- **UI conventions:** no browser `alert` or `confirm`; confirmations and forms use modals (native `<dialog>`). Switches are used for on/off options. Text areas do not resize.
- **Schema changes** are additive migrations (`0002` session details, `0003` invite role) that upgrade existing databases in place; the first migration is never edited again.

## First run, welcome, settings (latest)

- **Setup background:** a fluid shader (ThreeUI's "Fluid Field", recoloured and toned down) sits behind the wizard card and fades out slowly on the final overview, so the review step is fully dark, then fades back in if you go back. The invite page uses it too. It stops rendering once invisible and is skipped for reduced motion.
- **Welcome:** shown once per account. The server stores `users.welcomed_at`; `/api/auth/me` returns `welcome: true` until `POST /api/welcome/seen`. Seven long lines grow from the middle (bottom row first), are carved in two, and shrink into the K, which rises while the ring shader fades in, the title blurs in word by word, and the button fades in. Escape or a click skips it. Existing accounts were marked as welcomed by migration `0004`.
- **Password meter:** a checklist (length, lowercase, uppercase, number, symbol) and a red/yellow/green bar with an estimated offline crack time from zxcvbn-ts (loaded on first use). Only the length is enforced; the checklist and estimate are guidance, because forcing composition pushes people towards predictable passwords.
- **Settings tabs:** Profile, Security (password modal, sessions), Instance, IP detection, Email (SMTP, test mail), Webhooks (trigger tokens), About (version, website, source, open-source licenses dialog generated by `scripts/gen-licenses.mjs`).
- **Trigger webhook:** `POST /trigger` with a per-user token re-detects the address for auto-detect hosts (throttled to protect the echo services) and brings the records of all or the named domains (`?hosts=a,b`) up to date. Records that already show the current address are not sent to the provider again (`Engine.SyncHost`); ones whose last update failed or that hold another value are. "Update now" forces everything. Rate limited to one call per few seconds per user.
- **Dashboard checklist:** credential, host, first update, with a progress bar and links that open the right dialog (`?add=1`). It disappears once everything is done.
- **Lists:** custom dropdowns (keyboard accessible), centred empty states, and sort controls whose choice is remembered per page.
- **Favicon:** the 7-row K as SVG, PNG, ICO, touch icon and web manifest.

## Versions, updates, backups, themes (latest)
- **Versioning:** SemVer. Every build that is not a tagged release reports `0.0.0-indev` (or a `git describe` string) and is never offered an update; the first release is `1.0.0`. Tags are `vMAJOR.MINOR.PATCH`, the binary carries the number without the `v`. `internal/version` parses and compares; `RELEASING.md` is the checklist.
- **Updates:** `internal/updates` asks the GitHub releases API for the latest stable release (only the version number is requested). Settings, About shows the result, a manual check button, an automatic daily check (instance setting, off unless chosen) and the update modal. The modal calls `POST /api/update/apply`, which only accepts the tag the last check found, takes a `pre-update` backup, then relays the updater sidecar's JSON-lines progress. The container is replaced mid-stream, so the page polls `/api/about` until the new version answers and then reloads. Without `UPDATER_URL` and `UPDATER_SECRET` the page shows the manual `docker compose pull && docker compose up -d` command instead.
- **Backups:** `internal/backup`. A backup is `VACUUM INTO` (consistent while running), gzipped, with a JSON manifest (version, sha256, migrations, master-key fingerprint). The master key is deliberately not included. Stored in `KRONDNS_BACKUP_DIR` (default `backups/` beside the database), 0600. Daily at 03:00 server time when enabled (chosen in the wizard, Settings, Backups), keeping the last N automatic ones; manual, uploaded, `pre-restore` and `pre-update` backups are only removed by hand. Restore validates (gzip, integrity check, KronDNS tables, no newer migrations, checksum), takes a `pre-restore` backup, then copies every table in one transaction over the live connection (older backups work: missing columns take their defaults, then migrations run). A failed restore leaves the database untouched. Sessions are part of the data, so people signed in before the backup may be signed out.
- **Hosts:** "Update now" (one host, the selection, or all) and "Recheck IP" call `POST /api/hosts/sync` and `POST /api/ip/recheck`, which share the webhook's logic, skip the 15 s detection cache and are limited to one call per user every 5 s. `POST /api/hosts/bulk-delete` removes several hosts.
- **Selection:** `Selection` (a click with Shift selects the range in the order shown, across pages), `Check`, `SelectHeader` and `BulkBar` are used on hosts, credentials, users, invites, API tokens and backups. Bulk actions over single-row endpoints run one after another and report what failed.
- **Pagination, sorting and search:** all of it happens on the server. Every list endpoint (`/api/hosts`, `providers`, `users`, `invites`, `api-tokens`, `sessions`, `activity`, `backups`) takes `page`, `size` (1 to 100), `sort`, `q`, and `ids=1`, and answers `{items, total, page, size}`; a page past the end answers with the last page. `internal/server/listing.go` is the shared plumbing: sort keys map to fixed ORDER BY clauses, search words and `key:value` filters become placeholders (never string-built SQL), and `LIKE` wildcards typed by the user are literal. `q` takes free words (all must match) and filters such as `mode:push status:error provider:cloudflare`; several values of one key match any of them, different keys must all match, and an unknown `key:value` stays a plain word so IPv6 addresses search normally. `ids=1` returns the ids of every match in list order, which is what "Select all 240" and a Shift-click range across pages use (the page itself never loads more than its rows). In the browser `ServerList` (`serverlist.svelte.ts`) owns page, size, sort, the debounced search, the selection and a polling interval, and ignores answers older than the latest request. Hosts come with their records embedded. Bulk requests take at most 5000 ids; the hosts page deletes in pieces of 1000. The credential picker in the add-host dialog asks for the chosen provider's credentials (up to 100).
- **Themes:** Auto (follows the device), Light, Dark, saved per account (`users.theme`) and remembered in the browser so the first paint is right. Status colours are tokens in `app.css`.

## Alerts and list views (latest)
- **Alerts:** `internal/notify`. The engine reports every event it records through `Engine.OnEvent`; the notifier queues them (never blocking the engine), applies each user's choices (`notification_prefs`, defaults: failed updates on, the rest off) and sends one grouped message per user after 20 s. Three kinds: a domain update that gave up (once per record until it works again or 6 h pass), an IP address change (the first address a host gets is not a change), and an address that changed N times within H hours (counted from the events table, once per window per host). At most 10 messages per user per hour. Delivery goes through `Channel` implementations; email (to the account's own address, through the instance SMTP settings) is the first, Pushover, ntfy and the like would be more. Settings, Notifications is per user and has a test button.
- **List views:** `ListShell` lays rows on a shared grid with column titles and keeps the height of a full page, so the pager and everything below stay put on the last page. Tokens and Backups use it; Backups is full width.

## Providers
`internal/provider`: an adapter implements `Updater` (Update, Verify) and, when it can find the zone, `ZoneResolver`. Adding a provider is one file plus its test (`register(Kind{...}, factory)`); the credential dialog, validation and CLI pick it up from the registry, including an optional **Help** (text and a link that opens the provider's own page) and **optional fields**.

| Provider | How | Notes |
| --- | --- | --- |
| Cloudflare | API token | the dialog links to Cloudflare's token-template page with zone read and DNS edit preselected |
| DigitalOcean | API token | lists then updates or creates; an unchanged record is not written |
| Gandi | personal access token | LiveDNS `PUT` replaces the record set |
| deSEC | API token | bulk `PATCH` upserts; TTL is raised to the zone's minimum |
| Porkbun | API key and secret | looks the record up, then creates or edits; the domain needs API access switched on |
| IONOS Dynamic DNS | the `updateUrl` IONOS returns when Dynamic DNS is switched on for domains | `GET` on that address with `ipv4=` (A) or `ipv6=` (AAAA) added and any placeholders removed; IONOS sets every domain switched on there to that address, so the record name is not sent. Held to `https://*.api.hosting.ionos.com`. Verify is local only, since calling the address always changes the records. 0.2 requests/s because IONOS answers frequent calls with a rate limit |
| IONOS | API key (`prefix.secret`) | IONOS DNS API (`api.hosting.ionos.com`, `X-API-Key`), not IONOS Cloud. Finds the zone id, filters records by full name and type, rewrites a record only when its address, TTL or disabled flag differs, otherwise creates it; TTL is at least 60 |
| Namecheap | domain and its Dynamic DNS password | A records only; Verify is local (no check-only call) |
| Strato | DynDNS user and password | dyndns2 |
| DuckDNS | token | A records only (an IPv6 update could overwrite the IPv4 address); Verify is local |
| Any dyndns2 service | update address, user, password | No-IP, Dynu, DynDNS, FreeDNS, Hurricane Electric, routers' services… |
| Custom URL | an address with `{ip}`, `{hostname}`, `{type}` | any 2xx is success; the address (it may hold a key) is stored encrypted and never shown in errors |

Errors are classified once (`rest.go`): 429 and 5xx are retried (honouring `Retry-After`), other 4xx are final, and the provider's own message is kept. Adapters that need a zone find it from the account (longest matching zone), or from the credential's domain (several can be listed, separated by commas; the longest one a name lies in wins). Providers whose address a user types (generic dyndns2, custom URL) go through `internal/netsafe`: no redirects, and no connection to loopback, private or link-local addresses (that includes the cloud metadata address) unless the operator sets `KRONDNS_ALLOW_PRIVATE_TARGETS=true`; the push channels use the same client. **Written from the providers' documentation and tested against mocks only; none of them has run against the real service** (Hetzner is not included: its DNS API is being moved into the Cloud API and could not be checked).

## Sharing hosts and roles
A host has one owner (`hosts.user_id`) and can be shared with other accounts (`host_members`, migration 0011) as **viewer** (look: the host, its records, status, history and activity) or **editor** (also update it now and create and revoke its push tokens). Only the **owner** deletes it, changes its records and decides who it is shared with; a member can always leave. Being an instance administrator gives no access to other people's hosts. Every place that touches a host asks `needHost(user, id, minimum)` (`access.go`): a host you cannot see at all answers 404 (so ids reveal nothing), a viewer who tries more gets 403 and is told why. Lists use `hostsVisibleTo` / `hostsEditableBy` SQL fragments, so server-side paging, search, the dashboard counts and "Update all now" (editable hosts only, also for the webhook) all follow the same rule. Events carry `host_id`, so the activity feed and the 24-hour counts include shared hosts; failure and address alerts go to the owner and to editors, each by their own settings. Which credential a host uses is the owner's business: members see the records, not the credential's name. Filter with `role:viewer` and so on; CLI: `hosts share|unshare|members`.

## Audit log
`audit_log` (migration 0012): when, who (name copied in, so it still reads after an account is deleted), the action code (`host.share`, `user.role`, `auth.login_failed`…), what it was about, the host id when it concerns one, a small JSON detail and where it came from (`cli` for the command line). Entries are only added; the retention setting (Settings, Instance; default 365 days, or forever) is the only thing that removes them, once a day. Written by `s.audit(...)` after the action succeeded, and never fails the request; `s.audited(...)` wraps simple handlers (settings, backups, updates) so a refused change is not logged. Secrets never go in: no passwords or codes, only names, roles and token prefixes. Administrators read it all (`Audit log` in the menu, search such as `action:host actor:arne ip:cli`, CSV export with formula-looking names defused); everyone who can see a host sees that host's history; everyone sees their own sign-in and security activity under Settings, Security. CLI: `audit list`.

## Check interval
How often auto-detect hosts look up the public address is a setting (Settings, IP detection): a slider with 30 stops from 10 seconds to 1 year and, at the far right, "manual", which turns the schedule off (Update now, the webhook and reporting devices still work). The scheduler reads the setting every few seconds, so a change applies at once; `KRONDNS_DETECT_INTERVAL` is only the default until one is saved. The server accepts 0 or 10 s to 1 y; below 30 s the page warns that the free echo services may block an address that asks that often.

## Alert channels and state
Besides email, a person can add push channels (`internal/notify/push.go`, `channels.go`): **ntfy** (self-hostable, any server address) and **Pushover** (paid SaaS; ntfy is the self-hosted alternative). Settings are sealed with the master key (`notification_channels`, migration 0010) and never shown again; up to five per user, each with a test button. The HTTP client for a channel never follows redirects, and for non-administrators refuses connections to loopback, private and link-local addresses, so a user on a shared instance cannot aim the server at its own network (administrators may use a server on their LAN). What was already alerted about (failure alerts per record, flapping alerts per host) is kept in `alert_state` and read back on start, so a restart does not repeat an alert that went out a short while ago.

## Two-factor sign-in (TOTP)
`internal/auth/totp.go` implements RFC 6238 (HMAC-SHA1, 6 digits, 30 s steps, one step of clock skew; checked against the RFC's test vectors). The secret is sealed with the master key (`user_totp`, migration 0008). Turning it on is a password re-check, a QR code (drawn server-side as an SVG data URL, `rsc.io/qr`) and a first code; then ten single-use recovery codes are shown once (only hashes are stored). A code is accepted once: `UseTOTPStep` only moves `last_step` forward, so two requests with the same code cannot both pass. At sign-in, a right password on an account with two-factor gives a five-minute ticket (in memory, five guesses, per-IP limit) instead of a session; `POST /api/auth/login/2fa` with the ticket and a code (or recovery code) starts the session. Changing it later (turn off, new recovery codes) asks for the password again, rate-limited per account. A lost phone with no recovery codes is fixed on the server: `krondns users reset-2fa <user>`.

## Passkeys (WebAuthn)
`internal/server/webauthn.go` and `passkeys.go`, on `github.com/go-webauthn/webauthn` (no hand-rolled signature checking). Passkeys are discoverable credentials with user verification required, so one is a complete sign-in on its own (device plus unlock) and replaces the password and the TOTP code; the login page offers "Sign in with a passkey" without a username. The relying party ID and origin come from the instance's **public URL**, never from the request, so a look-alike site proxying to this server cannot be accepted; the flip side is that passkeys are bound to that host name (the settings page says so) and a public URL on an IP address or without a name cannot register any. The account's user handle is a random 32-byte value (`user_webauthn`), not its id. A ceremony's challenge lives in memory for five minutes and works once; adding or removing a passkey asks for the password again (rate-limited like the other security changes). The library's credential record (public key, sign counter, flags) is stored as JSON next to the indexed credential id (`passkeys`, migration 0009) and updated after each use. The browser side (`web/src/lib/webauthn.ts`) converts the JSON to the API's ArrayBuffers by hand, so it works on every browser with WebAuthn, not only the newest ones. Tested in Chromium with a virtual authenticator (register, sign in, remove).

## Command line
`krondns users|hosts|credentials|backup ...` (`internal/cli`, wired in `cmd/krondns/cli.go`) runs against the same database and key as the server, so `docker compose exec krondns krondns hosts list` works while the server runs (SQLite WAL allows a second process). Commands that have rules (creating a user, a credential, a host, syncing) call the server's own API in-process through `server.LocalClient`, acting as a user: the request context carries the user (an unexported key, so nothing from the network can set it), so validation, limits and ownership are exactly the web interface's. Direct database work is limited to what the API deliberately lacks (`users reset-password`, which also signs the account out everywhere) and to backups (`internal/backup`). Hosts and credentials belong to the oldest administrator unless `--user` names another account. Destructive commands need `--yes`; passwords come from a hidden prompt or `--password-stdin`; every list command takes the same search words and `key:value` filters as the web lists and `--json`. Jobs created by the CLI are picked up by the running server's worker within seconds (the queue is in the database).

## Code layout
- No source file is longer than about 400 lines. Handlers are grouped by topic (`hosts.go`, `providers.go`, `records.go`, `push.go`, `push_tokens.go`, `lists.go`, `listing.go`), the backup package is split into `backup.go`, `restore.go` and `schedule.go`, and large Svelte pages hand their dialogs and tabs to components under `web/src/lib/` (`hosts/`, `users/`, `settings/`, `setup/`, `dashboard/`).

## Planned (later)
- Real OAuth for Cloudflare (needs a client registered per instance; the prefilled token link is the stand-in).

## Behind a reverse proxy

`clientIP` (`internal/server/http.go`) is the address of the TCP peer. Only when that peer is inside `KRONDNS_TRUSTED_PROXIES` (empty by default) are `X-Forwarded-For` and `X-Real-IP` read: the entries of `X-Forwarded-For` are walked from the right and the first one that is not itself a trusted proxy is the client, so an address a client adds to the header is never believed. The address matters for the webhook and dyndns2 fallback ("the caller's address"), the rate limits on sign-in and push endpoints, the session list and the audit log. `X-Forwarded-Proto` decides the `Secure` cookie flag, and the proxy must forward `Host` (the same-origin check compares it).

## Wildcard names and credential edits

A host or record name may start with one wildcard label (`recordNameRe` in `hosts.go`): `*.example.com` lives in the zone of `example.com`, which is what zone lookup is asked about, and adapters turn it into the relative name `*`. A credential is edited with `GET/PUT /api/providers/{id}`: the GET returns the fields that are not secret and only whether each secret is set; the PUT keeps every secret field that comes back empty, verifies the result when something changed, and seals it again (a new ciphertext, which also refreshes the engine's adapter cache).

## Sign-in protection

`handleLogin` runs these checks in order, before the slow password hash:

1. Hard blocks: 5 failures per address and name, or 30 per address, in 15 minutes give `429` with `Retry-After`.
2. Account pace: failures per name across every address (`loginAcct`) set a minimum spacing between password checks for that name (none below 10 failures, then 2 s per ten failures, at most 30 s). It never locks the account, so failing on purpose cannot lock the owner out.
3. Captcha, when the `signin` setting is `always`, or `suspicious` and the counters look like guessing (`403` with `field: "captcha"`).
4. The password (a dummy hash is checked for unknown names, so timing does not reveal them).

The captcha (`internal/auth/captcha.go`) is a proof-of-work puzzle in the ALTCHA scheme: `challenge = SHA-256(salt + number)`, HMAC-signed with a key held in memory, single use, valid ten minutes. The browser solves it in a worker (`web/src/lib/captcha.worker.ts`, with its own SHA-256 because `crypto.subtle` needs https). It makes each automated guess cost work; it does not tell humans from bots, and the failure limits remain the real defence. Puzzles are requested from `GET /api/auth/captcha` (30 per minute per address). `GET /api/settings/connection` (admin) reports the peer address, the address KronDNS takes the request to come from, and whether forwarding headers are trusted.

