#!/usr/bin/env bash
# KronDNS installer.  Usage:
#   curl -fsSL https://<your-host>/install.sh | sudo bash
#   curl -fsSL https://<your-host>/install.sh | sudo bash -s -- --dir /srv/krondns --port 8080
set -euo pipefail

REPO="${KRONDNS_REPO:-peltonapp/KronDNS}"
DIR="/opt/krondns"
PORT="8080"
VERSION="latest"

while [ $# -gt 0 ]; do
  case "$1" in
    --dir)     DIR="$2"; shift 2 ;;
    --port)    PORT="$2"; shift 2 ;;
    --version) VERSION="$2"; shift 2 ;;
    -h|--help) sed -n '2,5p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done

say() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

command -v docker >/dev/null || die "docker is required (https://docs.docker.com/engine/install/)"
docker compose version >/dev/null 2>&1 || die "docker compose v2 plugin is required"
docker info >/dev/null 2>&1 || die "cannot talk to the docker daemon (run as root or add your user to the docker group)"
command -v curl >/dev/null || die "curl is required"
command -v openssl >/dev/null || die "openssl is required"

if [ "$VERSION" = "latest" ]; then
  BASE="https://github.com/$REPO/releases/latest/download"
else
  BASE="https://github.com/$REPO/releases/download/$VERSION"
fi

say "Installing to $DIR"
mkdir -p "$DIR"
cd "$DIR"

say "Downloading docker-compose.yml ($VERSION)"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
curl -fsSL "$BASE/docker-compose.yml" -o "$tmp/docker-compose.yml"
curl -fsSL "$BASE/SHA256SUMS" -o "$tmp/SHA256SUMS"
(cd "$tmp" && grep ' docker-compose.yml$' SHA256SUMS | sha256sum -c -) >/dev/null \
  || die "checksum mismatch for docker-compose.yml"
install -m 0644 "$tmp/docker-compose.yml" docker-compose.yml

if [ -f .env ]; then
  say "Keeping existing .env (secrets are not regenerated)"
else
  say "Generating secrets"
  umask 077
  cat > .env <<ENV
KRONDNS_SECRET_KEY=$(openssl rand -base64 32)
UPDATER_SECRET=$(openssl rand -hex 32)
KRONDNS_PORT=$PORT
KRONDNS_DIR=$DIR
KRONDNS_TAG=$VERSION
ENV
  say "Back up $DIR/.env: losing KRONDNS_SECRET_KEY makes stored provider credentials unrecoverable"
fi

say "Pulling images and starting"
docker compose pull
docker compose up -d

say "Waiting for KronDNS to become healthy"
for _ in $(seq 1 60); do
  if curl -fsS "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1; then
    say "Done. Open http://<this-host>:$PORT"
    code="$(docker compose logs krondns 2>/dev/null | grep -o 'SETUP CODE: [A-Z0-9-]*' | tail -1 | sed 's/SETUP CODE: //' || true)"
    if [ -n "$code" ]; then
      say "First-run setup code: $code  (enter it in the setup wizard)"
    else
      say "Already set up. If you need the code again: docker compose -f $DIR/docker-compose.yml logs krondns | grep 'SETUP CODE'"
    fi
    exit 0
  fi
  sleep 2
done
die "not healthy after 2 minutes; check: docker compose -f $DIR/docker-compose.yml logs"
