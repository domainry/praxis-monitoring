# Praxis Console observability and SLO contract

Praxis Console owns the browser facts. Praxis Monitoring owns their recording
rules, alerts, dashboard, and runbook. The Console `/metrics` endpoint publishes
only an installation-level operations projection; the protected typed snapshot
retains the Human Principal tenant boundary for tenant-visible diagnosis.

## Security and cardinality boundary

The metrics projection may contain only the fixed owner, module, topology,
dependency, SLO key, state, kind, and availability labels defined by the typed
Monitoring contract. Tenant, user, organization, browser, session, request,
URL, module entry, prompt, code, diff, tool input/output, error text, credential,
token, and secret values are forbidden.

The metrics caller is exactly `service:praxis-prometheus-scraper` with the single
`monitoring.metrics/read` grant and a short-lived Praxis Console Audience token.
The token's tenant binds the service-principal authorization transaction; it
does not select or label the installation-level metrics projection.

Descriptor and typed Snapshot remain restricted to `service:praxis-monitoring`
with exactly `monitoring.snapshot/read`; the two callers cannot cross routes.

## Source-owned browser signals

| Key | Objective | Window | Meaning |
| --- | ---: | ---: | --- |
| `console.login_shell` | 99% | 5 minutes | Login completes and the authenticated shell becomes usable. |
| `console.module_catalog` | 99% | 5 minutes | The signed module catalog loads and validates. |
| `console.module_asset_load` | 99% | 5 minutes | A selected Source Owner module asset loads and passes integrity checks. |
| `console.page_availability` | 99% | 5 minutes | The selected page reaches a usable terminal state. |

`console.identity` is a required dependency derived from the closed Identity
browser observation. With no observation it is `unknown`; configuration alone
does not make it available.

The initial alert requires at least 20 observations in the current source
window and five minutes below objective. Missing or low-volume evidence is not a
passing SLO and remains visibly unknown. Stage B must exercise firing and
resolved behavior against the same Console instance; static YAML validation is
not completion evidence.

The OpenMetrics writer removes the redundant `console.` owner prefix from the
`key` label, so rules and dashboards use `login_shell`, `module_catalog`,
`module_asset_load`, `page_availability`, and `identity`. The typed Snapshot
contract continues to use the fully qualified keys shown above.
