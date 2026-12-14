# Praxis LLM Gateway observability and SLO contract

## Ownership boundary

Praxis LLM Gateway publishes operational facts from its existing `31940`
process. Descriptor and typed Snapshot are Tenant-scoped and accept only
`service:praxis-monitoring` with exactly `monitoring.snapshot/read`. `/metrics`
is an installation-level projection and accepts only
`service:praxis-prometheus-scraper` with exactly `monitoring.metrics/read`.
Either caller using the other route is rejected. Prometheus receives only the
rotating short-lived token file and never a Workload private key.

## Safe installation-level projection

The metrics projection sums Source Owner SQL facts across Tenants without
publishing Tenant, Organization, User, Runtime, Request, Route, Provider,
Model, Endpoint, Prompt, Response, Context, Secret, Credential, Token,
Authorization Revision, Header, Body, or raw error labels. All five-minute SQL
queries enforce both the window lower bound and the observation-time upper
bound. Usage and Secret dependency outcomes are retained in independent
domain-separated Tenant buckets and are combined only while constructing the
installation projection.

The projection must not pretend that absent controls exist. Global concurrency,
Provider concurrency, and Provider circuit breaker remain `not_configured`
because the current Gateway does not implement those controls. Route capacity
uses only real active-route limits and current permits/buckets. Missing,
unobserved, or stale facts remain unknown rather than zero or healthy.

## Queue and SLO inputs

`llm_gateway.settlement_outbox` publishes depth, oldest age, arrival rate,
completion rate, and convergence state from committed Settlement Outbox facts.
The central stalled-queue alert requires non-zero depth, pressure, an oldest
item over 120 seconds, and five continuous minutes before firing.

The Source Owner publishes a five-minute objective of `0.99` for:

- `llm_gateway.model_call`;
- `llm_gateway.provider_attempt`;
- `llm_gateway.settlement`.

The OpenMetrics writer removes the `llm_gateway.` owner prefix from metric
`key` labels. Recording rules therefore use `model_call`, `provider_attempt`,
`settlement`, and `settlement_outbox`. SLO alerts require at least 20 outcomes;
low volume and absent evidence do not pass the objective.

## Alert and recovery policy

Alert coverage includes missing observation, owner unavailable, required
Provider/Usage/Secret dependency unavailable, stalled Settlement queue,
critical/exhausted route capacity, stale/unknown evidence, and SLO breach.
Recovery must be observed on the same Gateway instance and alert fingerprint.
Starting a second service, widening Audience or network access, accepting a
static token, replaying a Provider invocation, or bypassing Usage/Secret is
forbidden.
