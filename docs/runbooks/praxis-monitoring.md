# Praxis Monitoring runbooks

## Target unavailable

1. Confirm `/live` and `/ready` independently; never infer database readiness from process liveness.
2. Check the fixed service-principal Audience and the `monitoring.metrics/read` grant without copying the bearer token into a command history, ticket, or log.
3. Confirm the existing instance, database, Identity, and target-registry dependencies. Do not start a second instance or temporary port to make the alert green.
4. After repair, require the same target to scrape successfully and the alert to resolve.

## Capacity critical

1. Identify the exact `owner` and `key`; do not aggregate unknown capacity into zero.
2. For database connections, compare in-use connections with the configured pool limit and look for blocked requests.
3. For target registry capacity, remove obsolete targets or approve a reviewed limit change. Never raise the limit to hide unreachable targets.
4. Verify headroom and the firing alert again after the change.

## Dependency unavailable

1. Use the typed dependency key to select the owner runbook.
2. Keep business services running. Monitoring failure must not block Runtime, model calls, workers, or settlement.
3. Repair the dependency, then verify a fresh typed snapshot and alert resolution.

## Snapshot stale

1. Confirm target collection time and the target's source-owned `observed_at`; receive time is not observation time.
2. Check service-principal exchange, DNS pinning, TLS, and the target's protected snapshot route.
3. Do not replace stale evidence with cached green or zero values.
4. Verify the same target publishes a fresh observation before closing the incident.

## Expert link unavailable

1. Treat `not_configured` as a tenant configuration gap. Never fall back to the default Grafana organization or another tenant's datasource.
2. Verify the private Grafana registry file, exact tenant entry, public HTTPS base URL, positive organization ID, and provisioned Tempo/Loki datasource UIDs without copying Grafana credentials into the registry.
3. Confirm Grafana SSO and datasource tenant headers enforce the same tenant as the Human Principal. A generated URL is navigation, not authorization.
4. Keep the requested time window within the configured maximum and six-hour hard cap. The browser must never be given a free-form TraceQL or LogQL field.

## Alert source unavailable

1. Distinguish `not_configured` from `unavailable`. Neither state means there are zero active alerts.
2. Verify the private tenant registry selects the intended authenticated gateway, Audience, and network scope. Never fall back to another tenant profile or add a browser-supplied matcher.
3. Verify the short-lived Service Principal exchange and the exact `monitoring.alerts/read` grant without copying the bearer token into logs, tickets, shell history, or browser state.
4. Confirm the gateway enforces the token tenant before proxying Alertmanager v2. A native shared Alertmanager API without tenant enforcement is not a valid production endpoint.
5. Reject malformed or oversized upstream responses. Do not display Alertmanager annotations, arbitrary labels, receiver names, or generator URLs.

## Monitoring pipeline unknown or unavailable

1. Distinguish tenant `not_configured`, Prometheus read `unavailable`, a missing job, a stale sample, and an observed `up == 0`. They are different facts and none may be converted to healthy.
2. Verify the private `0600` Prometheus registry, exact tenant profile, fixed six unique job names, authenticated gateway Audience, and network scope. Never fall back to another tenant profile.
3. Verify the short-lived `monitoring.pipeline/read` grant and gateway tenant enforcement without copying the bearer token into logs, tickets, browser state, or shell history.
4. The browser must never receive or submit PromQL, endpoints, credentials, arbitrary labels, or raw Prometheus responses. Reproduce the fixed server-owned query only from a protected operator environment.
5. Check component availability, then inspect Prometheus rule failures, Alertmanager reload/delivery failures, Collector refused/enqueue/send failures and queue pressure, Loki discards, and Tempo refused/discarded spans.
6. Monitoring failure must not block business traffic. Repair the same configured component and require a fresh sample instead of starting a second instance or moving it to a temporary port.

## Alert acknowledgement conflicts

1. Refresh the tenant's active-alert feed and verify the exact 16-character Prometheus fingerprint still exists.
2. Do not derive an acknowledgement fingerprint from a deterministic diagnosis ID. Diagnosis and Alertmanager alert state are separate facts.
3. If Alertmanager is unavailable, keep acknowledgement unavailable; do not persist an unverified acknowledgement.
4. Acknowledgement records an operator fact only. It does not silence notifications, resolve the alert, or stop rule evaluation.
5. Confirm the request and stored result bind both the fingerprint and the exact Alertmanager `startsAt`. A later firing with the same labels is a new occurrence and must not inherit the old acknowledgement.
6. Operator notes follow the same occurrence boundary. Never paste API keys, provider tokens, passwords, private keys, prompts, code, or tool output into a reason or note; the service rejects recognizable credential material, but that detector is only defense in depth.

## Maintenance Silence is pending or retrying

1. Treat `pending`, `delivering`, and `retry` as not yet converged. Only `applied` proves the desired Alertmanager state was reconciled.
2. Verify the tenant registry, short-lived `monitoring.silences/read|write` grants, gateway tenant enforcement, and the `monitoring.silence_sync` queue evidence.
3. Do not edit the Alertmanager Silence comment, creator, annotation, time range, or exact matchers. Drift is rejected instead of being overwritten or deleted.
4. A cancelled window is committed first. The worker then finds the managed Silence by the random Window ID and removes it; a crash after deletion is safe because absence is an idempotent success.
5. A crash after creation but before database acknowledgement is recovered by listing the fixed Window ID annotation before retrying. Do not manually create a second Silence for the same window.

## Console observation missing or unknown

1. Distinguish a missing Console scrape, an `unknown` browser signal, and a stale signal. None is healthy and none may be converted to zero.
2. Verify the protected Console `/console/metrics` route with the `service:praxis-prometheus-scraper` principal and exact `monitoring.metrics/read` grant. Never copy the bearer token into Prometheus labels, logs, shell history, or tickets. The main `service:praxis-monitoring` principal is Snapshot-only and must be rejected here.
3. Console metrics are an installation-level, identifier-free operations projection. Tenant-specific evidence is available only through the protected typed snapshot path and must never be added as a metric label.
4. Check whether authenticated browsers are sending the closed observation kinds. Do not add prompts, code, tool output, URLs, error text, Tenant IDs, or User IDs to diagnose missing evidence.
5. Resolve only after the same Console target publishes fresh evidence. Do not start a second Console instance or point the scrape at another tenant.

## Console availability

1. Check Console `/live` and `/ready` independently, then inspect the fixed Edge route and the existing Console process.
2. Keep Source Owner modules independent: a Console shell failure must not be reported as a Model, Secret, Usage, Guard, or Runtime failure without their own evidence.
3. Inspect only bounded status codes and traces. Browser tokens, module bearer tokens, catalog signatures, code, and response bodies must not enter logs or incident notes.
4. Repair the same process and require both the owner status and the firing alert to recover.

## Console Identity dependency

1. Verify Identity readiness, Console-to-Identity network policy, Audience, callback registration, and the current authorization revision.
2. Do not bypass Identity by accepting caller-supplied Tenant/User headers, extending service-token lifetime, or adding a static fallback token.
3. Keep the dependency `unknown` when there are no recent browser observations; configuration presence alone is not evidence of availability.
4. Confirm a real login-shell observation succeeds and the alert resolves before closing the incident.

## Console SLO breach

1. Identify the exact closed SLO key: `console.login_shell`, `console.module_catalog`, `console.module_asset_load`, or `console.page_availability`.
2. The rule requires at least 20 installation-level observations in the current five-minute source window. Low or missing volume remains unknown and must not be reported as a successful SLO.
3. For module catalog or asset failures, verify catalog signature, digest/SRI, immutable asset route, module Audience, and Edge routing. Never log the signed catalog, bearer token, module source, or browser payload.
4. For login-shell failures, follow the Console Identity dependency procedure. For page availability, isolate the failing Source Owner before changing the Console shell.
5. Resolve only after the same SLO key remains at or above its source-owned objective and the alert clears.

## Identity observation missing or unknown

1. Verify the `praxis-identity` Prometheus target, then verify that the dedicated Scraper—not the main Monitoring process—has a current `identity.token` file and only the `praxis-identity / monitoring.metrics/read` grant.
2. The Identity `/metrics` route must accept only `service:praxis-prometheus-scraper`; Descriptor and Snapshot must accept only `service:praxis-monitoring`. Never merge these identities or mount either Workload private key into Prometheus.
3. Identity metrics are installation-level process facts. Do not add Tenant, User, Session, Email, Provider, Key ID, SAML/OIDC content, Token, Authorization Revision, or raw error labels to diagnose a missing observation.
4. An absent Target, unknown Source Provider fact, and stale signal are distinct states. Keep all three non-green and resolve only after the same Identity instance publishes fresh evidence.

## Identity availability and dependencies

1. Check the existing Identity `/live` and `/ready` endpoints, the database pool, authentication store, permission-publication state, audit/metadata dependencies, and signing material without starting a second service or port.
2. For a failing dependency, use the exact `key` carried by `PraxisIdentityDependencyUnavailable`; do not infer a healthy state from configuration presence or an empty result.
3. Never bypass Identity with a static service token, caller-supplied Tenant/User, widened Audience, longer TTL, disabled signature checks, or a direct database mutation.
4. Affected already-issued short-lived tokens follow their declared expiry and authorization-revision rules; new login, exchange, Tenant switch, and reauthorization fail closed while Identity is unavailable.
5. Resolve only after the same dependency and owner status recover and the original alert clears.

For the `sso` key, check provider availability and start a fresh, authorized
enterprise sign-in. A `503 auth.provider_unavailable` points to the upstream
OIDC connection or service. An account rejection is a sign-in outcome. The
dependency alert requires two minutes of continuously unavailable observations.
After a successful callback, confirm that the alert cleared and review the
five-minute error ratio until the previous failures expire.

## Identity capacity and SLO

1. Identify the exact capacity key before acting: Session/Lockout counts have no fabricated limit; HTTP/Application rate and Database Pool use only Source Owner limits. Unknown capacity must never be converted to zero.
2. Authentication, SSO authentication, and Token Exchange SLOs use closed five-minute request outcomes and require at least 20 observations before the breach rule fires.
3. Do not inspect or export credentials, browser sessions, SAML assertions, OIDC codes/claims, private keys, service tokens, or raw request bodies while diagnosing capacity or SLO.
4. For Security Failure capacity, use bounded status/outcome evidence only. Do not add source IP, Email, Tenant, User, Token, or error text to Metrics labels.
5. Resolve only after the same key returns below its Source Owner threshold or above its objective and the firing alert clears.

## LLM Gateway observation missing or unknown

1. Verify the `praxis-llm-gateway` Prometheus target and the dedicated Scraper's current `llm-gateway.token` file. The Scraper must have only `praxis-llm-gateway / monitoring.metrics/read`; the main Monitoring workload remains Snapshot-only.
2. `/metrics` must accept only `service:praxis-prometheus-scraper`; Descriptor and Snapshot must accept only `service:praxis-monitoring`. Never merge the callers, mount a Workload private key into Prometheus, or reuse one token file for another target.
3. Gateway Metrics are installation-level sums without Tenant, User, Route, Provider, Model, Request, Runtime, Prompt, Response, Secret, Credential, Token, endpoint, or raw error labels. Do not add any of these dimensions to diagnose a missing observation.
4. Distinguish a missing scrape, stale/unknown evidence, `not_configured`, and a real zero. Resolve only after the same Gateway instance publishes fresh evidence.

## LLM Gateway availability and dependencies

1. Check the existing Gateway `/live` and `/ready` routes, then use the alert `key` to distinguish Provider, Usage, and Secret failures. A configured but unobserved dependency stays `unknown` and must not be reported healthy.
2. Validate the exact upstream Audience, Workload identity, pinned HTTPS origin, DNS result, and least-privilege Grant without copying a Provider credential, Bearer token, DPoP proof, prompt, response, or raw error into logs, shell history, tickets, or labels.
3. Do not bypass an unavailable dependency with a static token, caller-supplied Tenant/User, widened network route, disabled TLS/DNS checks, skipped Usage admission/settlement, or direct Secret access.
4. Recover the same dependency path and require fresh Owner and Dependency observations before closing the incident.

## LLM Gateway settlement queue

1. Confirm `settlement_outbox` depth, oldest age, arrival rate, completion rate, and queue state. The alert requires non-zero depth, pressure, and an oldest item over 120 seconds; an empty queue is not a stalled queue.
2. Check the existing Settlement Worker, its unique Worker ID, Usage connectivity, claim lease expiry, retry classification, and database readiness. Never start a second ad-hoc worker or mutate the outbox directly.
3. Do not mark pending settlement as successful, replay Provider calls, discard dead letters, or paste Usage responses and admission/receipt material into incident systems.
4. Resolve only when the same queue is converging or empty, oldest age falls, and the alert clears.

## LLM Gateway capacity and SLO

1. Route concurrency and requests-per-minute capacities are installation-level sums of Source Owner route limits and current usage; global/provider limiters and the provider circuit remain explicitly `not_configured` until real implementations exist.
2. `model_call`, `provider_attempt`, and `settlement` SLOs use closed five-minute outcomes and require at least 20 observations before a breach alert fires. Missing or low-volume evidence remains unknown, not successful.
3. Capacity exhaustion identifies pressure but does not authorize raising route limits, merging Tenant credentials, disabling admission, or bypassing Usage. Confirm the exact Source Owner configuration and active permits first.
4. Investigate only identifier-free aggregate evidence. Provider/Model/Route/Tenant/User/Request labels, prompts, outputs, credentials, tokens, and raw upstream errors are forbidden.
5. Resolve only after the same capacity or SLO key recovers and the original alert clears.

## Secret observation missing or unknown

1. Verify the `praxis-secret` Prometheus target and the dedicated Scraper's current `secret.token` file. The Scraper must have only `praxis-secret / monitoring.metrics/read`; the main Monitoring workload remains Snapshot-only.
2. `/metrics` must accept only `service:praxis-prometheus-scraper`; Descriptor and Snapshot must accept only `service:praxis-monitoring`. Never merge the callers, mount a Workload private key into Prometheus, or reuse another target's token.
3. Secret Metrics are installation-level sums of closed outcomes. Tenant, User, Secret, Grant, Route, Connection, Key Version/ARN, Value Store Locator, Authorization Revision, Token, Value, Data Key, Nonce, Ciphertext, Header, Body, and raw error labels are forbidden.
4. Distinguish a missing scrape, stale/unknown evidence, `not_configured`, and a real zero. Resolve only after the same Secret instance publishes fresh evidence.

## Secret availability and dependencies

1. Check the existing Secret `/live` and `/ready` routes, then use the alert `key` to distinguish Value Store and production KMS failures. Local KEK mode keeps KMS `not_configured`; it must not be reported available.
2. Validate the exact KMS/Secrets Manager Role, Session Policy, resource tags, key policy, storage backend, and network path without exporting Secret values, ciphertext, data keys, nonces, ARN details, credentials, or raw provider errors.
3. Do not bypass KMS or Value Store failure with a shared static cloud credential, a cross-Tenant role, local plaintext fallback, direct database mutation, weakened envelope encryption, or disabled authorization.
4. Secret rotation and revocation are synchronous transactions in the current Source Owner. Do not invent or operate a Lease/Rotation/Revoke queue; those signals remain `not_configured` until a real background queue exists.
5. Recover the same dependency path and require fresh Owner and Dependency observations before closing the incident.

## Secret SLO breach

1. Identify the exact closed SLO key: `operation`, `encryption`, or `decryption`. Each uses the five-minute installation window and requires at least 20 outcomes before a breach alert fires.
2. Missing or low-volume evidence remains unknown, not successful. A failed Secret operation may be caused by authorization, KMS, Value Store, or cryptography; diagnose through bounded status and trace correlation without accessing payloads.
3. Never paste Secret values, keys, ciphertext, provider credentials, tokens, request bodies, or raw errors into logs, labels, tickets, dashboards, or incident notes.
4. Resolve only after the same SLO key remains at or above its Source Owner objective and the alert clears.

## LLM Usage observation missing or unknown

1. Verify the `praxis-llm-usage` Prometheus target and the dedicated Scraper's current `llm-usage.token` file. The Scraper must have only `praxis-llm-usage / monitoring.metrics/read`; the main Monitoring workload remains Snapshot-only.
2. `/metrics` must accept only `service:praxis-prometheus-scraper`; Descriptor and Snapshot must accept only `service:praxis-monitoring`. Never merge the callers, mount a Workload private key into Prometheus, or reuse another target's token.
3. Usage Metrics are installation-level sums without Tenant, User, Request, Route, Provider, Model, Pricing, Token Evidence, Authorization Revision, Account, Balance, Policy, credential, body, or raw error labels. Do not add these dimensions to diagnose missing evidence.
4. Distinguish a missing scrape, stale or unknown evidence, `not_configured`, and a real zero. Resolve only after the same Usage instance publishes fresh evidence.

## LLM Usage availability and database dependency

1. Check the existing Usage `/live` and `/ready` routes, then verify the `database` dependency state. A query failure makes durable Invocation and Ledger facts unknown; it is not a zero-outcome window.
2. Validate the configured database endpoint, credentials mount, schema ownership, transaction health, and network path without exporting a DSN, password, Tenant/User identifier, balance, policy, pricing, token evidence, or raw database error.
3. Shared database connection capacity intentionally remains `not_configured` in Usage business metrics. Inspect it only through the platform infrastructure view; do not add `sql.DB.Stats()` to Tenant or installation metrics.
4. Do not bypass the database with an in-memory ledger, direct balance mutation, fabricated settlement receipt, widened Tenant predicate, or another service instance. Recover the same database path and require fresh Owner and Dependency observations.

## LLM Usage SLO breach

1. Identify the exact closed SLO key: `admit`, `idempotency`, `invocation_outcome`, `ledger_write`, or `settlement`. Each uses the five-minute installation window and requires at least 20 outcomes before a breach alert fires.
2. Only atomically committed Ledger Entries count as successful `ledger_write` evidence. Failed or unknown settlement must not be rewritten as success, retried by replaying a Provider call, or repaired by editing the ledger directly.
3. Diagnose from identifier-free aggregate status and trace correlation only. Never expose Tenant/User/Request IDs, Account or Balance data, Policy, Provider/Model/Pricing, Token Evidence, authorization revisions, credentials, prompts, outputs, tool results, or raw errors.
4. Resolve only after the same SLO key remains at or above its Source Owner objective and the original alert clears.

## LLM Guard observation missing or unknown

1. Verify the `praxis-llm-guard` Prometheus target and the dedicated Scraper's current `llm-guard.token` file. The Scraper must have only `praxis-llm-guard / monitoring.metrics/read`; the main Monitoring workload remains Snapshot-only.
2. `/metrics` must accept only `service:praxis-prometheus-scraper`; Descriptor and Snapshot must accept only `service:praxis-monitoring`. Never merge callers, mount a Workload private key into Prometheus, or reuse another target's token.
3. Guard Metrics are installation-level aggregates without Tenant/User/Session/Message/Finding/Decision/Review, Prompt/Context, model release/endpoint, credential, token, or raw error labels. Do not add these dimensions to diagnose missing evidence.
4. Distinguish a missing scrape, stale or unknown evidence, `not_configured`, and a real zero. Resolve only after the same Guard instance publishes fresh evidence.

## LLM Guard availability and dependencies

1. Check the existing Guard `/live` and `/ready` routes, then use the alert `key` to distinguish Database, Classifier, and required Safety Model failures. A configured but unobserved backend is `unknown`, not healthy.
2. Validate only the exact configured model origin, TLS/DNS path, release binding, timeout, and protected token file. Never export a model token, Prompt, Context, Finding, Decision, Admission Artifact, Tenant/User identity, endpoint detail, or raw upstream response into logs, labels, shell history, or tickets.
3. Do not bypass a required backend, disable Fail-closed, widen network egress, switch to an unreviewed release, accept caller-reported identity, or mutate the Guard database directly.
4. Recover the same dependency path and require fresh Owner and Dependency evidence before closing the incident.

## LLM Guard review queue

1. Confirm `review_queue` depth, oldest age, arrival rate, completion rate, and state. The alert requires non-zero depth, pressure, and an oldest item over 120 seconds; `classification_queue` must remain `not_configured` because classification is synchronous.
2. Check the existing management UI, reviewer authorization, Identity reauthorization, database readiness, and review transaction failures. Do not open a second queue consumer or invent an automatic approval worker.
3. Never expose Prompt/Context, Finding evidence, Decision payload, Admission Artifact, reviewer identity, Tenant/User identifier, token, or raw error while diagnosing backlog. Use bounded counts and protected trace correlation only.
4. Do not approve, reject, delete, or rewrite Findings to clear the metric. Resolve only after authorized review traffic makes the same queue converge and the original alert clears.

## LLM Guard SLO breach

1. Identify the exact closed SLO key: `admission` or `fail_closed`. Admission uses objective `0.99`; Fail-closed uses `1.0`; both require at least 20 outcomes before a breach alert fires.
2. A required classifier or safety backend failure must remain fail closed. Never convert unavailable or unknown evidence into an allow decision, retry by duplicating a message ID, or mint an Admission Artifact outside Guard.
3. Diagnose from identifier-free outcome, dependency, latency, and protected trace evidence only. Prompts, contexts, tool results, model payloads, findings, identities, credentials, and raw errors are forbidden in metrics and incident notes.
4. Resolve only after the same SLO key remains at or above its Source Owner objective and the original alert clears.

## Control observation missing or unknown

1. Verify the `praxis-control` Prometheus target and the dedicated Scraper's current `control.token` file. The Scraper must have only `praxis-control / monitoring.metrics/read`; the main Monitoring workload remains Snapshot-only.
2. `/metrics` must accept only `service:praxis-prometheus-scraper`; Descriptor and Snapshot must accept only `service:praxis-monitoring`. Never merge the callers, mount a Workload private key into Prometheus, or reuse another target's token.
3. Control Metrics are installation-level aggregate facts without Tenant, User, Runtime, Node, Workspace, Owner Key, Fencing token, endpoint, path, Prompt, code, tool data, credential, token, or raw error labels.
4. Distinguish a missing scrape, stale or unknown evidence, `not_configured`, and a real zero. Resolve only after the same Control instance publishes fresh evidence.

## Control availability and dependencies

1. Check the existing Control `/live` and `/ready` routes, then use the alert `key` to distinguish Node Freshness, Runtime Driver, and Placement failures.
2. Verify the configured Driver reconciler, durable Runtime/Assignment state, signed Node heartbeat, fencing revision, and command receipt without exposing a Node ID, Runtime ID, Tenant/User identity, endpoint, Bootstrap material, or raw error.
3. Local Docker and Kubernetes currently have no Remote Docker durable command history; their queue and lifecycle SLO facts remain `not_configured`. Do not convert configuration presence or current Runtime count into health or capacity.
4. Do not bypass a failed dependency by accepting Node-reported Tenant/User ownership, widening an Assignment, disabling fencing, mutating Control tables, starting a second Control service, or changing the port.
5. Recover the same dependency path and require fresh Owner and Dependency evidence before closing the incident.

## Control runtime command queue

1. Identify the exact queue key: `runtime_provision_commands`, `runtime_stop_commands`, or `runtime_remove_commands`. Confirm depth, oldest age, arrival rate, completion rate, and convergence state.
2. The alert requires non-zero depth, growing or non-converging state, and an oldest command over 120 seconds. A real empty queue is stable; missing evidence is Unknown.
3. Check Node freshness, delivery receipt, fencing revision, Driver readiness, and the existing reconciler. Never mark a command complete, delete it, or rewrite its Tenant/Owner/Node binding directly to clear the metric.
4. Resolve only when the same durable queue converges and the original alert clears.

## Control runtime lifecycle SLO

1. Identify `runtime_provision` or `runtime_recovery`. Each uses closed five-minute command outcomes and requires at least 20 completions before a breach alert fires.
2. Missing or low-volume evidence remains Unknown, not successful. Future-dated commands are outside the current observation window.
3. Diagnose from identifier-free outcomes, dependency state, queue convergence, and protected trace correlation only. Runtime/Node/Tenant/User identifiers, endpoints, Bootstrap material, Prompt, code, tool results, credentials, and raw errors are forbidden in Metrics and incident notes.
4. Resolve only after the same SLO key remains at or above its Source Owner objective and the original alert clears.

## Runtime observation missing or unknown (`/runbooks/praxis-runtime-observation`)

1. Verify the Runtime protected `/metrics` and `/internal/monitoring/v2/snapshot` routes with the short-lived `x-praxis-activity-token` header; never pass credentials in query parameters, Prometheus labels, logs, or tickets.
2. Distinguish a missing Runtime scrape, a stale/unknown signal, `not_configured` optional admission, and a real zero. None of the first three may be converted into healthy or zero.
3. Runtime metrics are bounded low-cardinality aggregates. Workspace ID, Session ID, Run ID, Prompt, tool payload, code, token, and raw error labels are forbidden.
4. Resolve only after the same Runtime instance publishes fresh evidence and the alert clears.

## Runtime availability and dependencies (`/runbooks/praxis-runtime-availability`, `/runbooks/praxis-runtime-dependency`)

1. Inspect the Runtime `/health` endpoint and use the alert `key` to distinguish `runtime.identity_principal`, `runtime.local_state`, and `runtime.message_admission` failures.
2. When `runtime.local_state` is unavailable, local capacity and outbox queue signals remain explicitly `unknown` with no fabricated zeros; check local PostgreSQL state, read-only rootfs tmpfs mounts, and workspace quiesce state.
3. Never bypass Identity principal validation, disable message admission fail-closed checks, or export secrets, prompts, or workspace files into incident notes.
4. Repair the same Runtime dependency path and confirm both the owner status and dependency alert resolve.

## Runtime capacity and outbox queues (`/runbooks/praxis-runtime-capacity`, `/runbooks/praxis-runtime-queue`)

1. Identify the exact capacity key (`runtime.runs`, `runtime.workspaces`, `runtime.provider_sessions`, `runtime.pending_approvals`) or queue key (`runtime.fact_outbox`, `runtime.usage_outbox`, `runtime.workspace_events`).
2. Confirm Source Owner limits, current headroom, and convergence state without inventing unobserved limits, growth rates, or drain ETAs.
3. For outbox backlog (`runtime.fact_outbox`, `runtime.usage_outbox`), verify Control/Usage delivery health and event persistence errors; do not delete pending outbox rows to silence the alert.
4. Resolve only after headroom or queue convergence recovers on the same Runtime instance and the original alert clears.

## Runtime execution SLO (`/runbooks/praxis-runtime-slo`)

1. Identify the exact closed SLO key: `runtime.run_lifecycle`, `runtime.event_persistence`, `runtime.approval_resolution`, or `runtime.workspace_command`. Each uses the five-minute window and requires at least 20 observations before breaching.
2. Diagnose through bounded status codes and W3C `traceparent` correlation only; prompts, code, tool output, workspace/session/run identifiers, and credentials are forbidden.
3. Resolve only after the same SLO key stays at or above its Source Owner objective and the alert clears.

## Node observation missing or unknown (`/runbooks/praxis-node-observation`)

1. Verify the Node loopback `/metrics` and `/internal/monitoring/v2/snapshot` routes using the exact `x-praxis-node-token` header without leaking the token into logs, labels, or shell history.
2. Distinguish a missing scrape, stale/unknown evidence, `not_configured` (for example optional `node.relay`), and a real zero.
3. Node metrics are host-level aggregates without Tenant, User, Runtime, Workspace, Container, volume path, credential, or raw error labels.
4. Resolve only after the same Node daemon publishes fresh evidence and the alert clears.

## Node availability and dependencies (`/runbooks/praxis-node-availability`, `/runbooks/praxis-node-dependency`)

1. Use the alert `key` to isolate `control`, `docker`, or `host_firewall` failures (`relay` stays `not_configured` when direct mode is used).
2. Inspect Node daemon connectivity to Control, Docker daemon readiness, and host firewall rules without weakening container hardening (`cap_drop=ALL`, `no-new-privileges`, `readonly_rootfs`, non-root UID) or bypassing Control placement fencing.
3. Do not start a duplicate Node daemon or bind a temporary port. Recover the same dependency and confirm the alert resolves.

## Node capacity and SLO (`/runbooks/praxis-node-capacity`, `/runbooks/praxis-node-slo`)

1. Identify the exact capacity key (`cpu_reservation`, `memory_reservation`, `disk`, `runtime_slots`, `volume_reservation`) or SLO key (`ensure_runtime`, `image_pull`, `snapshot`, `artifact_upload`, `security_template_validation`).
2. Never fabricate limits for `volume_reservation` or convert unknown host capacity into zero; investigate reclaimed containers, image cache, and host disk space before adjusting reviewed Node limits.
3. `security_template_validation` uses objective `1.0` and must fail closed on any invalid hardening template; other host SLOs use `0.99` and require at least 20 observations before firing.
4. Resolve only after the same host capacity or SLO key recovers and the alert clears.

## Relay observation missing or unknown (`/runbooks/praxis-relay-observation`)

1. Verify the Relay loopback `/metrics` and `/internal/monitoring/v2/snapshot` routes using the exact `x-praxis-monitoring-token` header; reject browser origins and query credentials.
2. Distinguish a missing scrape, stale/unknown evidence, `not_configured`, and a real zero.
3. Relay metrics are installation-level aggregates without Tenant, User, Node, Route, authorization revision, ticket, proof, or ciphertext payload labels.
4. Resolve only after the same Relay process publishes fresh evidence and the alert clears.

## Relay availability and dependencies (`/runbooks/praxis-relay-availability`, `/runbooks/praxis-relay-dependency`)

1. Inspect the Relay `/health` route and verify the required `identity_trust` dependency (Identity trust bundle file permissions, regular-file checks, key rotation, and signature verification).
2. Never bypass Relay ticket or holder-proof verification, relax Origin/CORS restrictions, or disable replay protection to restore traffic.
3. Repair trust bundle refresh on the same Relay instance and require fresh `identity_trust` availability and alert resolution.

## Relay capacity, queues, and SLO (`/runbooks/praxis-relay-capacity`, `/runbooks/praxis-relay-queue`, `/runbooks/praxis-relay-slo`)

1. Identify the exact capacity key (`active_connections`, `tunnels`, `in_flight_bytes`, `replay_cache`, `stale_tunnels`, `bandwidth`), queue key (`node_outbound`, `response_delivery`), or SLO key (`forward`, `ticket_validation`, `tunnel`).
2. For `stale_tunnels` or `node_outbound`/`response_delivery` backpressure, inspect Node tunnel liveness and downstream read stalls without inspecting opaque ciphertext payloads or logging route/principal identifiers.
3. SLO breach alerts require at least 20 observations in the five-minute window; missing or low-volume evidence remains unknown, not green.
4. Resolve only after capacity headroom, queue convergence, or SLO ratio recovers on the same Relay instance and the firing alert clears.
