# Praxis Identity observability and SLO contract

## Ownership boundary

Praxis Identity publishes installation-level operational facts from its existing
`31810` process. Domainry Identity remains the Source Owner for Session,
Lockout, Rate Limit, Database Pool, Permission Publication, and dependency
state. The Praxis wrapper adds only bounded Authentication, SSO Authentication,
Token Exchange, Security Failure, signing-material, and token-lifetime facts.

The main `service:praxis-monitoring` workload may read Descriptor and Snapshot
with exactly `monitoring.snapshot/read`. The separate
`service:praxis-prometheus-scraper` workload may read `/metrics` with exactly
`monitoring.metrics/read`. Either caller using the other route is rejected.
Prometheus receives only the rotating short-lived token file and never a
Workload private key.

## Safe installation-level projection

Metrics may contain only closed Owner, Capacity, Queue, Dependency, SLO,
Availability, and State labels declared by the Monitoring contract. They must
not contain Tenant, Organization, User, Email, Session, Provider, Application,
Key ID, Authorization Revision, Token, SAML/OIDC content, request path, raw
error, or credential material.

Process-wide Session and Lockout counts intentionally have no fabricated
configured limit. HTTP/Application Rate and Database Pool utilization are
published only when the Source Owner exposes a real limit. Missing or failed
collection remains `unknown`, never zero or healthy.

## SLO inputs

The Source Owner publishes a five-minute objective of `0.99` for:

- `identity.authentication_requests`;
- `identity.sso_authentication_requests`;
- `identity.token_exchange_requests`.

Recording rules normalize the owner prefix from the metric `key`; alerts require
at least 20 observations before declaring an SLO breach. Low volume, missing
scrapes, and stale evidence remain distinct unknown states.

SSO request outcomes include authorization decisions. The separate `sso`
dependency uses the outcome of completed callbacks. An account rejection does
not add an availability sample. An OIDC provider transport failure, HTTP 429,
or 5xx makes the callback return `503 auth.provider_unavailable`, with no
provider response content. A completed callback after recovery provides a
fresh success sample. Recent failures expire after five minutes.

## Alert and recovery policy

Alert coverage includes missing observation, owner unavailable, required
dependency unavailable, critical/exhausted capacity, stale/unknown evidence,
and SLO breach. Each alert is owned by Identity and links to the central
Monitoring runbook. Recovery must be observed on the same Identity instance
and alert fingerprint; starting a second process, accepting a static token,
widening Audience/Tenant, or bypassing Identity authorization is forbidden.
