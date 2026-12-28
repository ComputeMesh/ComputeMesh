#!/bin/sh
# Creates the settings and passwords for a new server. Usage: ./init.sh mesh.example.com
set -eu
cd "$(dirname "$0")"
domain=${1:?usage: ./init.sh mesh.example.com}
[ ! -e .env ] || { echo ".env already exists: keeping it" >&2; exit 1; }
umask 077
random() { openssl rand -hex 24; }
cat > .env <<END
DOMAIN=$domain
DB_PASSWORD=$(random)
KC_ADMIN_PASSWORD=$(random)
MESH_API_KEY=$(random)
# The email address of the platform operator, and addresses allowed to open the
# sign-in administration.
OPERATOR_EMAIL=
# 1 lets anyone ask to register a company. Off: the operator adds companies.
MESH_SIGNUP=0
# Captcha for that form, from dash.cloudflare.com under Turnstile.
MESH_TURNSTILE_SITEKEY=
MESH_TURNSTILE_SECRET=
ADMIN_IPS=127.0.0.1
# Email, for example smtp://user:password@mail.example.com:587
MESH_SMTP_URL=
MESH_SMTP_FROM=
END
mkdir -p import ../../bin/dist
MESH_APP_URL="https://$domain" python3 -I ../keycloak/realm.py > import/realm.json
chmod 755 import; chmod 644 import/realm.json
echo "Wrote .env and import/realm.json. Next: docker compose up -d --build"
