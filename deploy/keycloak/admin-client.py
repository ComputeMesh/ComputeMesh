"""Gives the ComputeMesh server its own account in Keycloak, so it can manage
companies and people, and creates the platform operator. Safe to run again.
Secrets are read from and written to files, never printed. In development these
are in ~/.computemesh; a server sets MESH_KC_URL and MESH_SETUP_DIR, where the
one file .env holds them."""
import email.utils
import json
import os
import secrets
import time
import urllib.error
import urllib.parse
import urllib.request

BASE = os.environ.get("MESH_KC_URL", "http://127.0.0.1:8180")
REALM, NAME = "computemesh", "computemesh-admin"
HOSTED = os.environ.get("MESH_SETUP_DIR")
HOME = HOSTED or os.path.expanduser("~/.computemesh")
PASSWORDS = HOME + ("/.env" if HOSTED else "/keycloak.env")
SETTINGS = HOME + ("/.env" if HOSTED else "/env")


def env(path):
    return dict(l.strip().split("=", 1) for l in open(path) if "=" in l and not l.startswith("#"))


def call(method, path, body=None, token=None, form=None):
    data = urllib.parse.urlencode(form).encode() if form else json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method)
    if token:
        req.add_header("Authorization", "Bearer " + token)
    if data is not None and not form:
        req.add_header("Content-Type", "application/json")
    with urllib.request.urlopen(req) as res:
        text = res.read()
        return json.loads(text) if text else None


# The sign-in service takes a few minutes to start the first time.
for attempt in range(180):
    try:
        call("GET", f"/realms/{REALM}")
        break
    except OSError:
        if attempt == 179:
            raise SystemExit("The sign-in service did not answer. See: docker compose logs keycloak")
        time.sleep(5)

password = env(PASSWORDS)["KC_ADMIN_PASSWORD"].strip("'\"")
token = call("POST", "/realms/master/protocol/openid-connect/token",
             form={"grant_type": "password", "client_id": "admin-cli", "username": "admin", "password": password})["access_token"]
api = "/admin/realms/" + REALM
found = call("GET", api + "/clients?clientId=" + NAME, token=token)
if not found:
    call("POST", api + "/clients", {"clientId": NAME, "name": "ComputeMesh server", "publicClient": False,
         "serviceAccountsEnabled": True, "standardFlowEnabled": False, "directAccessGrantsEnabled": False}, token)
    found = call("GET", api + "/clients?clientId=" + NAME, token=token)
client = found[0]["id"]
# From Keycloak 26.8.2 the admin API also wants this scope. Older versions lack it.
for scope in call("GET", api + "/client-scopes", token=token):
    if scope["name"] == "kc-admin-api":
        call("PUT", api + f"/clients/{client}/default-client-scopes/{scope['id']}", token=token)
# Invitations are sent by the sign-in service, through the same mail server.
settings = env(SETTINGS)
mail, sender = (settings.get(k, "").strip("'\"") for k in ("MESH_SMTP_URL", "MESH_SMTP_FROM"))
if mail and sender:
    u = urllib.parse.urlsplit(mail)
    address = email.utils.parseaddr(sender)[1]
    smtp = {"host": u.hostname, "port": str(u.port or (465 if u.scheme == "smtps" else 587)), "from": address,
            "fromDisplayName": "ComputeMesh", "ssl": str(u.scheme == "smtps").lower(),
            "starttls": str(u.scheme != "smtps").lower()}
    if u.username:
        smtp.update(auth="true", user=urllib.parse.unquote(u.username), password=urllib.parse.unquote(u.password or ""))
    call("PUT", api, {"smtpServer": smtp}, token)
# Our design for invitations, and let them name the company: an attribute that
# only administrators can write.
call("PUT", api, {"emailTheme": "computemesh"}, token)
profile = call("GET", api + "/users/profile", token=token)
profile["unmanagedAttributePolicy"] = "ADMIN_EDIT"
call("PUT", api + "/users/profile", profile, token)
account = call("GET", api + f"/clients/{client}/service-account-user", token=token)["id"]
manager = call("GET", api + "/clients?clientId=realm-management", token=token)[0]["id"]
# Only what managing companies and their people needs.
roles = [call("GET", api + f"/clients/{manager}/roles/{r}", token=token)
         for r in ("manage-users", "view-users", "query-users", "query-groups", "view-realm")]
call("POST", api + f"/users/{account}/role-mappings/clients/{manager}", roles, token)
try:
    call("POST", api + "/roles", {"name": "platform-admin", "description": "Runs ComputeMesh itself"}, token)
except urllib.error.HTTPError as err:
    if err.code != 409:
        raise
# The platform's own sign-in, for the Admin page. Its first password is kept in
# keycloak.env and must be changed at first use.
name = os.environ.get("MESH_OPERATOR", "operator")
if not call("GET", api + f"/users?exact=true&username={name}", token=token):
    path = PASSWORDS
    first = env(path).get("KC_OPERATOR_PASSWORD")
    if not first:
        first = secrets.token_urlsafe(12)
        open(path, "a").write(f"KC_OPERATOR_PASSWORD={first}\n")
    call("POST", api + "/users", {"username": name, "enabled": True, "emailVerified": True,
         "email": os.environ.get("MESH_OPERATOR_EMAIL") or name + "@example.test", "firstName": "Platform", "lastName": "Operator",
         "requiredActions": ["UPDATE_PASSWORD", "CONFIGURE_TOTP"],
         "credentials": [{"type": "password", "value": first, "temporary": True}]}, token)
    user = call("GET", api + f"/users?exact=true&username={name}", token=token)[0]["id"]
    call("POST", api + f"/users/{user}/role-mappings/realm", [call("GET", api + "/roles/platform-admin", token=token)], token)
# The operator can do everything, so a password alone is not enough: without an
# authenticator app yet, setting one up is asked for at the next sign-in.
operator = call("GET", api + f"/users?exact=true&username={name}", token=token)[0]
if not any(c["type"] == "otp" for c in call("GET", api + f"/users/{operator['id']}/credentials", token=token)):
    actions = sorted(set(operator.get("requiredActions", [])) | {"CONFIGURE_TOTP"})
    call("PUT", api + f"/users/{operator['id']}", {**operator, "requiredActions": actions}, token)
secret = call("GET", api + f"/clients/{client}/client-secret", token=token)["value"]
lines = [l for l in open(SETTINGS) if "MESH_KC_CLIENT_SECRET=" not in l]
if lines and not lines[-1].endswith("\n"):
    lines[-1] += "\n"
open(SETTINGS, "w").write("".join(lines) + f"MESH_KC_CLIENT_SECRET={secret}\n")
os.chmod(SETTINGS, 0o600)
print("The server's Keycloak account is ready. Restart the API.")
