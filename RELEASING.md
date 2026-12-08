# Releasing

KronDNS uses [Semantic Versioning](https://semver.org). Until the first release every build
reports `0.0.0-indev`, and a development build is never offered an update. The first
release is `1.0.0`.

1. Move the `[Unreleased]` notes in `CHANGELOG.md` under a new `## [X.Y.Z] - date` heading.
2. Commit, then tag: `git tag vX.Y.Z && git push origin vX.Y.Z`. The tag must be
   `vMAJOR.MINOR.PATCH`, optionally with a pre-release part such as `v1.1.0-rc.1`;
   the release workflow refuses anything else.
3. The workflow builds `ghcr.io/peltonapp/krondns:vX.Y.Z` and `krondns-updater:vX.Y.Z` for
   amd64 and arm64, signs them with cosign, and publishes a GitHub release with
   `docker-compose.yml`, `install.sh` and `SHA256SUMS`. Pre-releases are marked as such
   and do not move the `latest` tag.

Image tags carry the `v` (`:v1.0.0`) as the git tag does; the binary reports `1.0.0`.
Local builds: `make build` uses `git describe` and falls back to `0.0.0-indev`.
