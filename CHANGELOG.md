# Changelog

All notable changes to KronDNS are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

Everything so far is development (`0.0.0-indev`). The first release will be `1.0.0`.

Built so far: first-run wizard, multi-user accounts and invites, hosts and credentials (Cloudflare), update by
webhook, dyndns2 and push, IP detection with quorum, one-click updates, daily backups with restore, themes,
pagination and bulk actions.

### Added
- A credential's domain field takes several domains separated by commas (Namecheap, and dyndns2 services): each name uses the longest listed domain it lies in, and a bad entry is refused when the credential is saved. Namecheap passwords are per domain, so list several only when they share one.
- Providers: DigitalOcean, Gandi, deSEC, Porkbun, DuckDNS, any dyndns2 service and a custom URL.
- Share hosts with other accounts as viewer or editor; shared hosts show up in the list, dashboard, activity and alerts.
- Audit log: who did what and when, with search, CSV export, a history per host and retention.
- Check interval slider (10 seconds to 1 year, or manual).
- Push alerts through ntfy (self-hostable) and Pushover; alert state survives restarts.
- Providers: Strato (dyndns2) and Namecheap (dynamic DNS), and a Cloudflare button that opens the token page with the right permissions filled in.
- Passkeys: sign in with a fingerprint, face, device PIN or security key, with no username or password.
- Two-factor sign-in with an authenticator app (TOTP), with recovery codes; `krondns users reset-2fa`.
- Command line: `krondns users|hosts|credentials|backup` (list, create, delete, sync, token, reset-password, create/restore backups), usable while the server runs.

### Fixed
- Dropdowns: scrolling the list (wheel, touch or the arrow keys) used to close it, so long lists could not be scrolled. Type-to-select now works while the list is closed or open, repeats of a letter step through the matches, a space inside a typed word no longer picks the row, Home/End/PageUp/PageDown work, and the mouse no longer steals the keyboard's highlight.
- A database directory the server cannot write to now fails with a message that names the path and the cause (in Docker: mount a volume at `/data` or `chown 65532:65532` the mounted directory) instead of SQLite's "unable to open database file (14)".
- Behind a reverse proxy every client looked like the proxy. `KRONDNS_TRUSTED_PROXIES` names the proxies whose `X-Forwarded-For` / `X-Real-IP` are believed, so a webhook without `ip=`, the rate limits, sessions and the audit log see the real address.

### Changed
- Lists page, sort and search on the server (hosts, credentials, users, invites, tokens, sessions, activity, backups): only the visible page is loaded, search takes words and `key:value` filters, and "Select all" works across pages.
