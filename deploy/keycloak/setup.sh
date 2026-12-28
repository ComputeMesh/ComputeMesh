#!/bin/sh
# Local Keycloak for development: test users and random passwords. Not for production.
set -eu
dir=$(cd "$(dirname "$0")" && pwd)
home="$HOME/.computemesh"
mkdir -p "$home/keycloak-import"
umask 077
[ -f "$home/keycloak.env" ] || printf 'KC_ADMIN_PASSWORD=%s\nKC_DEMO_PASSWORD=%s\n' "$(openssl rand -hex 12)" "$(openssl rand -hex 8)" > "$home/keycloak.env"
. "$home/keycloak.env"
python3 -I "$dir/realm.py" "$KC_DEMO_PASSWORD" > "$home/keycloak-import/realm.json"
chmod 755 "$home/keycloak-import"; chmod 644 "$home/keycloak-import/realm.json"
docker rm -f mesh-keycloak >/dev/null 2>&1 || true
docker run -d --name mesh-keycloak -p 127.0.0.1:8180:8080 \
  -e KC_BOOTSTRAP_ADMIN_USERNAME=admin -e KC_BOOTSTRAP_ADMIN_PASSWORD="$KC_ADMIN_PASSWORD" \
  -v "$dir/theme/computemesh:/opt/keycloak/themes/computemesh:ro" \
  -v "$home/keycloak-import:/opt/keycloak/data/import:ro" \
  quay.io/keycloak/keycloak:26.8.4 start-dev --import-realm
