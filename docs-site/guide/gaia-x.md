---
aside: false
pageClass: wide-page
---

# Gaia-X readiness

Gaia-X is a European framework that lets companies check who provides a digital service and under which rules. This page shows how ComputeMesh is built to fit it, and what is still missing.

::: warning Not Gaia-X compliant today
No application has been made, and ComputeMesh has no Gaia-X credential or label. ComputeMesh is not connected to the Gaia-X association. We will name a credential here only after a Gaia-X Digital Clearing House has issued it.
:::

## The goal

The goal is **Gaia-X Standard Compliance** for a ComputeMesh service. It is based on signed statements that the service's operator publishes and a clearing house checks. We work from [Compliance Document 4.0.0](https://docs.gaia-x.eu/policy-rules-committee/compliance-document/4.0.0/) of September 2026, and its [criteria for general digital services](https://docs.gaia-x.eu/policy-rules-committee/compliance-document/4.0.0/criteria_digital_services/). Gaia-X has to confirm that this category fits; the criteria for cloud services are longer.

## How ComputeMesh fits

| Gaia-X asks for | Criterion | In ComputeMesh | State |
|---|---|---|---|
| A provider that can be identified | PA1.1, DS1.2.1 | A signing tool for the operator's credentials. The key stays off the server | Built, needs the operator's certificate |
| Name, version and contact of the service | DS1.1.1, DS1.1.2, DS1.2.2 | Part of the signed service description | Built |
| Terms that cannot change unnoticed | DS1.3.1, DS1.3.2 | The description holds a link to the terms and their fingerprint | Built, needs the operator's terms |
| The kind of service | DS1.3.3 | Part of the service description | Built |
| The data protection rules and measures | DS1.4.1, DS1.4.2 | A link from the service description | Built, needs the operator's privacy documents |
| Taking your data with you | DS1.4.3, DS1.4.4 | [Download your data](./data-protection#download-your-data) in the app or through the API | Built. Complete deletion is still done by the operator |
| Descriptions that software can read | DS1.5.1 | Signed credentials in the Gaia-X vocabulary 2.5.0 | Checked against the published rules on our own computer, not yet by a clearing house |

## Principles it shares with the design

- **Self-determination.** Each provider decides on price, conditions and partners. Each consumer decides where its work runs.
- **Your data takes the direct path.** On computemesh.io, job files do not pass through the ComputeMesh server.
- **Known location.** Consumers can require a country or the EU. Each machine shows where that information comes from.
- **No lock-in.** The code is open source, storage is your own, and you can [host your own server](./hosting).
- **Agreements that software checks.** ComputeMesh keeps the terms both companies accepted, and enforces the limits.

## Who does what

| | Task |
|---|---|
| **Operator** | Is a legal entity with a registration number. Publishes terms and privacy documents, gets a certificate from an approved provider, signs and submits |
| **Provider** | Later, can publish credentials of its own, signed with its own key. ComputeMesh does not read them yet |
| **Consumer** | Nothing. It can check the published credentials |

If you run your own server, you apply for your own service. A credential for computemesh.io would not cover it. [The design note](https://github.com/ComputeMesh/ComputeMesh/blob/main/design/gaia-x.md) explains the steps.

Gaia-X releases new rules several times a year, so we check them again before applying.
