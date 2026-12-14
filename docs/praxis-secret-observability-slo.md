# Praxis Secret observability and SLO contract

## Ownership boundary

Praxis Secret publishes operational facts from its existing `31942` process.
Descriptor and typed Snapshot are Tenant-scoped and accept only
`service:praxis-monitoring` with exactly `monitoring.snapshot/read`. `/metrics`
is an installation-level projection and accepts only
`service:praxis-prometheus-scraper` with exactly `monitoring.metrics/read`.
Either caller using the other route is rejected. Prometheus receives only the
rotating short-lived token file and never a Workload private key.

## Safe installation-level projection

The Source Owner records only closed event kind, time, and success in a
domain-separated Tenant digest bucket. At most 256 Tenant buckets and 2048
events per Tenant are retained. Tenant Snapshot reads one verified bucket;
installation Metrics combine buckets only while constructing the response.

Metrics may not contain Tenant, Organization, User, Secret, Grant, Route,
Connection, Key Version/ARN, Value Store Locator, Authorization Revision,
Token, Value, Data Key, Nonce, Ciphertext, Header, Body, credential, or raw
error labels. Bucket digests are internal only and are never serialized.

## Source-owned truth

The current Secret implementation performs rotation and revocation
synchronously and has no Lease, Rotation, or Revoke worker queue. Those queue
signals remain `not_configured`; an empty fabricated queue would be false
health. KMS is required only in production `aws_kms` mode. Local KEK mode keeps
KMS `not_configured`, while Value Store remains a required dependency.

The Source Owner publishes a five-minute objective of `0.99` for:

- `secret.operation`;
- `secret.encryption`;
- `secret.decryption`.

The OpenMetrics writer removes the `secret.` owner prefix from metric `key`
labels. SLO alerts require at least 20 outcomes; low volume and absent evidence
remain unknown rather than passing the objective.

## Alert and recovery policy

Alert coverage includes missing observation, owner unavailable, required Value
Store or configured KMS dependency unavailable, stale/unknown evidence, and SLO
breach. Recovery must be observed on the same Secret instance and alert
fingerprint. Starting a second service, sharing cloud credentials, weakening
envelope encryption, using plaintext fallback, or bypassing Tenant/Owner/Grant
authorization is forbidden.
