# Design: preparing for Gaia-X

> **An idea for later.** ComputeMesh is not Gaia-X compliant, has not applied, and has no Gaia-X credential or label.

## Goal

Obtain Standard Compliance for one service offering: ComputeMesh itself, run by one legal entity. Member companies can later add their own credentials. Catena-X is out of scope.

## What Gaia-X asks for

From [Compliance Document 4.0.0](https://docs.gaia-x.eu/policy-rules-committee/compliance-document/4.0.0/) (September 2026), whose process description still follows the Loire release:

- A private key (RSA or EC) with a certificate from a Gaia-X approved trust service provider.
- The public part published through `did:web`.
- Three signed credentials (JWT): legal person, legal registration number (VAT ID, LEI or EORI, issued by a Gaia-X notary), and acceptance of the Gaia-X terms.
- A presentation of these, verified by a Gaia-X Digital Clearing House (GXDCH). Service credentials follow.

### Which criteria apply

Release 4.0.0 added [general digital services](https://docs.gaia-x.eu/policy-rules-committee/compliance-document/4.0.0/criteria_digital_services/): criteria DS1.1.1 to DS1.5.1, all met by declaration. ComputeMesh is a platform that connects companies and owns no machines, so the credentials are built for this category. The [cloud service criteria](https://docs.gaia-x.eu/policy-rules-committee/compliance-document/4.0.0/criteria_cloud_services/) are longer: they also ask for contracts, subcontractors, a security policy and more. **Ask Gaia-X which category applies before submitting.** Both use the same identity, signing and publishing, so a change of category adds statements and documents, not architecture. `service.extra` in the configuration adds further properties.

A service is only as compliant as the [services it declares it depends on](https://gaia-x.gitlab.io/policy-rules-committee/compliance-document/overarching_rules/). This includes where ComputeMesh is hosted.

## Architecture

```mermaid
flowchart LR
  subgraph Offline["Operator's own computer"]
    K[Signing key] --> S[gaiax sign tool]
  end
  subgraph Server["computemesh.io"]
    D["/.well-known/did.json and certificate chain"]
    C["/gaia-x/*.json signed credentials"]
    F[Service facts from configuration]
  end
  F --> S
  S -->|signed files| C
  S -->|presentation| G[GXDCH notary and compliance]
  G -->|result| S
  G -.reads.-> D
  G -.reads.-> C
```

| Part | What it does | Where |
|---|---|---|
| Identity | The `did:web` document and certificate chain | `internal/gaiax` |
| Signing tool | Builds and signs credentials, submits them. **The key never goes to the server** | `cmd/gaiax`, `internal/gaiax` |
| Publishing | Serves a fixed list of signed files from `MESH_GAIAX_DIR`, read only | `internal/gaiax`, `cmd/api` |
| Service facts | Legal name, address, registration number, terms; further service properties under `extra` | `~/.computemesh/gaiax/config.json`, outside the repository |
| Data export | `POST /v1/export`, which the credentials declare for DS1.4.3 and DS1.4.4 | `internal/store/export.go` |
| Result | Showing the issued label and its expiry, only while valid | not built |

The server holds no signing key, so taking over the server does not let anyone sign as the company.

## Member companies (later)

- Each company signs its own credentials with its own key. ComputeMesh never holds it.
- The company profile gains a registration number and a credential address.
- The marketplace shows "verified" only after checking signature, trust anchor and expiry.
- Provider terms (hours, countries, job length, price, VM only) can be exported as machine-readable policies.

## Phases

| Phase | Result | Needs |
|---|---|---|
| 0 | Legal entity, registration number, terms, privacy policy, imprint, data processing agreement | A lawyer |
| 1 | Identity, signing tool and publishing, tried with test values | Code only |
| 2 | Real certificate, credentials for the legal entity | Phase 0, a certificate from an approved provider |
| 3 | Service offering credential and Standard Compliance | Phase 2, compliant or declared hosting |
| 4 | Member company verification | A customer who asks |

## How to run it

```sh
go run ./cmd/gaiax init                 # then fill in ~/.computemesh/gaiax/config.json
read -rs GAIAX_PASSPHRASE; export GAIAX_PASSPHRASE
go run ./cmd/gaiax key                  # key and certificate request
# send request.csr to an approved provider, save their answer as chain.pem
go run ./cmd/gaiax build                # signs into ~/.computemesh/gaiax/public
# copy public/ to the server's MESH_GAIAX_DIR
go run ./cmd/gaiax submit               # test instances
go run ./cmd/gaiax submit -production   # the real submission
```

## Checking against the official rules

`https://w3id.org/gaia-x/2.5.0` answers with the SHACL shapes for `Accept: text/turtle`, and with the JSON-LD context for `Accept: application/ld+json`. Write the unsigned credentials with

```sh
GAIAX_DUMP=/some/folder go test ./internal/gaiax -count=1
```

and check them with a SHACL validator. Gaia-X puts the type on the credential, while the shapes describe its subject: move the type to `credentialSubject` first. Its own example at `https://gaia-x.eu/.well-known/legal-person.json` passes only that way.

## Security

| Risk | Measure |
|---|---|
| Server is taken over | It holds no key, only signed public files |
| Key file is copied | Encrypted with a passphrase (PBKDF2, AES-256-GCM), readable by its owner only, never overwritten |
| Key copied into the published folder by mistake | Only listed file names are served, and anything that looks like a key is refused |
| Wrong or expired certificate | `build` and `submit` check key, domain, dates and chain order |
| Test result shown as real | A test answer is saved aside and never published |
| Production submission by accident | Needs `-production` |

Back up the key and its passphrase apart from each other. If the key leaks, ask the provider to revoke the certificate, then make a new key.

## Still to do

- A legal entity, terms, privacy policy, imprint and data processing agreement.
- A certificate from an approved provider. Sources say an eIDAS certificate or EV SSL.
- **Check the credentials against the test clearing house.** Their content passes the SHACL shapes of vocabulary 2.5.0 (see below), but signatures, the DID document and the submission are untried. The test instances may still require a certificate of a kind you have to buy.
- Confirm the current release, and put its context address in the configuration.
- Ask Gaia-X about the category, and decide whether to declare the hosting service as a dependency.
- Delete a company's data on request with one command. Until then `deletion_methods` must describe what the operator really does.
- Renew within a year.
