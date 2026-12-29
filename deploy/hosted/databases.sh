#!/bin/sh
# Runs once, when the database is first created. The server and the sign-in
# service each get a login that owns its own database and cannot open the other.
set -eu
: "${API_DB_PASSWORD:?run ./init.sh first}" "${KC_DB_PASSWORD:?run ./init.sh first}"
psql -v ON_ERROR_STOP=1 -v api="$API_DB_PASSWORD" -v kc="$KC_DB_PASSWORD" -U postgres <<'SQL'
CREATE ROLE computemesh LOGIN PASSWORD :'api';
CREATE ROLE keycloak LOGIN PASSWORD :'kc';
CREATE DATABASE computemesh OWNER computemesh;
CREATE DATABASE keycloak OWNER keycloak;
REVOKE ALL ON DATABASE computemesh, keycloak FROM PUBLIC;
SQL
