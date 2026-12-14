# Praxis Control observability and SLO contract

## Ownership boundary

Praxis Control publishes operational facts from its existing `31900` process.
Descriptor and typed Snapshot are Tenant-scoped and accept only
`service:praxis-monitoring` with exactly `monitoring.snapshot/read`. `/metrics`
is an installation-level projection and accepts only
`service:praxis-prometheus-scraper` with exactly `monitoring.metrics/read`.
Either caller using the other route is rejected. Prometheus receives only its
rotating short-lived token file and never a Workload private key.

## Safe installation-level projection

Tenant Snapshot applies the verified Principal Tenant before reading Runtime,
Command, Assignment, and Node freshness facts. Installation Metrics use a
separate Source Port and aggregate only Runtime state counts, Remote assignment
freshness counts, Provision/Stop/Remove command depth and rates, and closed
Provision/Recovery outcomes. Five-minute windows have both a lower bound and
the exact observation-time upper bound.

Neither projection publishes Tenant, User, Runtime, Node, Workspace, Owner Key,
Fencing token, command identifier, endpoint, artifact, path, Prompt, code, tool
data, credential, token, or raw error. Installation SQL projects aggregate
counts and timestamps only; it does not serialize a row identifier or grouping
dimension.

## Source-owned truth

Remote Docker has durable command queues and Node heartbeat evidence, so its
Provision/Stop/Remove queue and lifecycle SLO facts come from Control's database.
Local Docker and Kubernetes currently reconcile directly and have no equivalent
durable command history; those queue and SLO keys remain `not_configured` rather
than reporting an invented zero or success ratio.

Tenant Runtime capacity also remains `not_configured` until an authoritative
limit is owned by Control. Current Runtime count is not a limit. Runtime Driver
health comes from the existing process reconciler; Placement and Node Freshness
come from durable Control state. Missing or stale evidence remains Unknown or
Unavailable according to the Source Owner contract.

Provision and Recovery use a five-minute objective of `0.99`. SLO alerts require
at least 20 completed outcomes. Queue alerts require a non-zero queue, growing
or non-converging state, and an oldest command age above 120 seconds.

## Alert and recovery policy

Alert coverage includes missing observation, owner unavailable, required
dependency unavailable, stalled Runtime command queues, stale or unknown
evidence, and SLO breach.

Recovery must be observed on the same Control instance and alert fingerprint.
Starting a second service, changing the listener port, completing commands by
direct database writes, weakening Tenant predicates, accepting Node-reported
Tenant/User ownership, bypassing fencing, widening NetworkPolicy, or mounting a
Control or Monitoring Workload key into Prometheus is forbidden.
