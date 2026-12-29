#!/bin/sh
# For a server set up before each service had its own database login: creates
# the two logins, hands each its database and writes the passwords to .env.
# Make a backup first. Then: ./split-database.sh && docker compose up -d
set -eu
cd "$(dirname "$0")"
umask 077
. ./.env
[ -z "${API_DB_PASSWORD:-}" ] || { echo "already done: .env has API_DB_PASSWORD" >&2; exit 1; }
api=$(openssl rand -hex 24) kc=$(openssl rand -hex 24)
sql() { docker compose exec -T db psql -v ON_ERROR_STOP=1 -q -U postgres "$@"; }
# On standard input, so that no password shows in the list of processes.
sql <<SQL
BEGIN;
DROP ROLE IF EXISTS computemesh;
DROP ROLE IF EXISTS keycloak;
CREATE ROLE computemesh LOGIN PASSWORD '$api';
CREATE ROLE keycloak LOGIN PASSWORD '$kc';
COMMIT;
SQL
for name in computemesh keycloak; do
  sql -d "$name" <<SQL
BEGIN;
ALTER DATABASE $name OWNER TO $name;
REVOKE ALL ON DATABASE $name FROM PUBLIC;
ALTER SCHEMA public OWNER TO $name;
DO \$\$ DECLARE o record; BEGIN
  FOR o IN SELECT c.oid::regclass AS id, c.relkind AS kind FROM pg_class c
    WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r','p','v','m','S')
    -- a sequence that belongs to a column follows its table
    AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = c.oid AND d.classid = 'pg_class'::regclass AND d.deptype IN ('a','i') AND c.relkind = 'S') LOOP
    EXECUTE format('ALTER %s %s OWNER TO $name', CASE o.kind WHEN 'S' THEN 'SEQUENCE' WHEN 'v' THEN 'VIEW' WHEN 'm' THEN 'MATERIALIZED VIEW' ELSE 'TABLE' END, o.id);
  END LOOP;
  FOR o IN SELECT p.oid::regprocedure AS id FROM pg_proc p WHERE p.pronamespace = 'public'::regnamespace LOOP
    EXECUTE format('ALTER ROUTINE %s OWNER TO $name', o.id);
  END LOOP;
END \$\$;
COMMIT;
SQL
done
cat >> .env <<END
API_DB_USER=computemesh
API_DB_PASSWORD=$api
KC_DB_USER=keycloak
KC_DB_PASSWORD=$kc
END
echo "Done. Now run: docker compose up -d"
