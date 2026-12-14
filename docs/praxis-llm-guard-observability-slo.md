# Praxis LLM Guard observability and SLO contract

## Ownership boundary

Praxis LLM Guard publishes operational facts from its existing `31930` process.
Descriptor and typed Snapshot are Tenant-scoped and accept only
`service:praxis-monitoring` with exactly `monitoring.snapshot/read`. `/metrics`
is an installation-level projection and accepts only
`service:praxis-prometheus-scraper` with exactly `monitoring.metrics/read`.
Either caller using the other route is rejected. Prometheus receives only the
rotating short-lived token file and never a Workload private key.

## Safe installation-level projection

Admission, Fail-closed, Classifier, and Safety Model observations retain only
closed kind, success, occurrence time, and bounded latency in at most 256
domain-separated Tenant digest buckets, each with at most 4096 events. Tenant
Snapshot reads one verified bucket; installation Metrics merge buckets only
while constructing the response. Digests are never serialized.

The installation Review Queue query returns only pending count, oldest pending
time, and five-minute arrival and completion counts. It does not select or
publish Decision, Review, Finding, Tenant, User, Session, Message, Prompt,
Context, model release, upstream endpoint, credential, token, or raw error
data. Tenant Snapshot uses a separate query with an exact `tenant_id` predicate.

## Source-owned truth

`guard.classification_queue` remains `not_configured` because classification is
synchronous and no queue exists. `guard.review_queue` is the real durable human
review backlog. Its state derives from depth, oldest age, and arrival/completion
rates; missing database evidence is `unknown`, not an empty queue.

Required dependencies are `guard.database` and the configured required model
backends. A required backend's latest failure is `unavailable`; a later success
may restore current reachability while the five-minute error ratio keeps the
owner degraded. Optional missing backends remain `not_configured`.

The Source Owner publishes a five-minute objective of `0.99` for
`guard.admission` and `1.0` for `guard.fail_closed`. The OpenMetrics writer
removes the `guard.` prefix, so rules use `admission`, `fail_closed`, and
`review_queue`. SLO alerts require at least 20 outcomes.

## Alert and recovery policy

Alert coverage includes missing observation, owner unavailable, required
dependency unavailable, stalled Review Queue, stale or unknown evidence, and
SLO breach. Low volume and absent evidence remain unknown rather than passing.

Recovery must be observed on the same Guard instance and alert fingerprint.
Starting a second service, widening Tenant or Audience, accepting a static
token, bypassing a required classifier, changing a Finding or Review directly,
disabling Fail-closed, exposing prompt/context, or issuing an Admission outside
the signed workflow is forbidden.
