"""Writes the development realm. Usage: realm.py DEMO_PASSWORD"""
import json
import sys

APP = "http://127.0.0.1:8081"


def mapper(name, kind, config):
    base = {"access.token.claim": "true", "id.token.claim": "false"}
    return {"name": name, "protocol": "openid-connect", "protocolMapper": kind, "config": {**base, **config}}


def user(name, first, last, role, company=None):
    u = {"username": name, "enabled": True, "emailVerified": True, "email": name + "@example.test",
         "firstName": first, "lastName": last, "realmRoles": [role],
         "credentials": [{"type": "password", "value": sys.argv[1], "temporary": False}]}
    if company:
        u["groups"] = ["/companies/" + company]
    if name in ("alice", "carol"):
        u["realmRoles"].append("company-admin")
    return u


print(json.dumps({
    "realm": "computemesh", "displayName": "ComputeMesh", "displayNameHtml": "ComputeMesh",
    "enabled": True, "loginTheme": "computemesh", "sslRequired": "external",
    "registrationAllowed": False, "bruteForceProtected": True,
    "roles": {"realm": [{"name": "consumer", "description": "Deploys jobs"},
                        {"name": "provider", "description": "Shares hardware"},
                        {"name": "company-admin", "description": "Acts for a company in the marketplace"},
                        {"name": "platform-admin", "description": "Runs ComputeMesh itself"}]},
    "groups": [{"name": "companies", "subGroups": [{"name": "acme"}, {"name": "globex"}]}],
    "clients": [{
        "clientId": "computemesh-web", "name": "ComputeMesh dashboard", "enabled": True,
        "publicClient": True, "standardFlowEnabled": True, "directAccessGrantsEnabled": False,
        "redirectUris": [APP + "/"], "webOrigins": [APP],
        "attributes": {"pkce.code.challenge.method": "S256", "post.logout.redirect.uris": APP + "/"},
        "protocolMappers": [
            mapper("api-audience", "oidc-audience-mapper", {"included.custom.audience": "computemesh-api"}),
            mapper("groups", "oidc-group-membership-mapper", {"claim.name": "groups", "full.path": "true"}),
        ],
    }],
    "users": [user("alice", "Alice", "Martin", "consumer", "acme"), user("bob", "Bob", "Keller", "consumer", "acme"),
              user("peter", "Peter", "Novak", "provider"),
              user("carol", "Carol", "Weber", "provider", "globex")],
}, indent=2))
