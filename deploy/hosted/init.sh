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
API_DB_USER=computemesh
API_DB_PASSWORD=$(random)
KC_DB_USER=keycloak
KC_DB_PASSWORD=$(random)
KC_ADMIN_PASSWORD=$(random)
MESH_API_KEY=$(random)
# The email address of the platform operator, and the addresses, separated by
# spaces, that may open the sign-in administration and use MESH_API_KEY.
OPERATOR_EMAIL=
# 1 lets anyone ask to register a company. Off: the operator adds companies.
MESH_SIGNUP=0
# 0 switches prices off, for use inside one company.
MESH_BILLING=1
ADMIN_IPS=127.0.0.1
# Days after which finished jobs, their logs and the activity log are deleted.
# 0 keeps them for ever; your privacy policy should name the number.
MESH_RETENTION_DAYS=0
# Email, for example smtp://user:password@mail.example.com:587
MESH_SMTP_URL=
MESH_SMTP_FROM=
END
mkdir -p import gaiax docs ../../bin/dist
MESH_APP_URL="https://$domain" python3 -I ../keycloak/realm.py > import/realm.json
# Read by services that do not run as this user.
chmod 755 import gaiax docs ../../bin/dist; chmod 644 import/realm.json
echo "Wrote .env and import/realm.json. Next: docker compose up -d --build"
