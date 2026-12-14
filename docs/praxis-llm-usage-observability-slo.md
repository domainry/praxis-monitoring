# Praxis LLM Usage observability and SLO contract

## Ownership boundary

Praxis LLM Usage publishes operational facts from its existing `31941` process.
Descriptor and typed Snapshot are Tenant-scoped and accept only
`service:praxis-monitoring` with exactly `monitoring.snapshot/read`. `/metrics`
is an installation-level projection and accepts only
`service:praxis-prometheus-scraper` with exactly `monitoring.metrics/read`.
Either caller using the other route is rejected. Prometheus receives only the
rotating short-lived token file and never a Workload private key.

## Safe installation-level projection

The runtime recorder indexes at most 256 independent Tenant buckets by an
irreversible domain-separated digest and retains at most 2048 closed events per
Tenant. Tenant Snapshot reads one verified bucket. Installation Metrics merge
only event kind, occurrence time, and success while constructing the response;
the digest is never serialized.

The installation SQL projection reads only five-minute Invocation Outcome
counts and committed Ledger Entry counts. It does not read or publish Account,
Balance, Policy, Credit Adjustment, Tenant, User, Request, Route, Provider,
Model, Pricing, Token Evidence, Authorization Revision, credential, request
body, or raw error data. Every SQL window has both a lower and upper time bound.

## Source-owned truth

`usage.database` is a required dependency. `usage.database_connections`
remains `not_configured` in both Tenant Snapshot and installation Metrics:
`sql.DB.Stats()` reflects a shared pool and would expose cross-Tenant activity
without proving infrastructure capacity. Platform Monitoring must observe that
capacity outside the business Source Owner.

The Source Owner publishes a five-minute objective of `0.99` for:

- `usage.admit`;
- `usage.idempotency`;
- `usage.invocation_outcome`;
- `usage.ledger_write`;
- `usage.settlement`.

The OpenMetrics writer removes the `usage.` owner prefix from metric `key`
labels, so rules use `admit`, `idempotency`, `invocation_outcome`,
`ledger_write`, and `settlement`. Only atomically committed Ledger Entries are
counted as successful writes. When the database is unavailable, durable
Invocation and Ledger inputs become `unknown`; they are never converted to zero.

## Alert and recovery policy

Alert coverage includes missing observation, owner unavailable, required Usage
database unavailable, stale or unknown evidence, and SLO breach. SLO alerts
require at least 20 outcomes; low volume and absent evidence remain unknown
rather than passing the objective.

Recovery must be observed on the same Usage instance and alert fingerprint.
Starting a second service, accepting a static token, widening Audience or
Tenant scope, changing a balance or policy, forging a Ledger Entry, replaying a
Provider call, or bypassing admission and settlement is forbidden.
