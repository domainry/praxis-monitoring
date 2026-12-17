# Praxis Monitoring

Praxis Monitoring is the tenant-scoped operations control plane for Praxis services. It turns source-owned typed observations into deterministic incident, capacity, queue, dependency, and SLO conclusions while delegating expert telemetry exploration to Grafana, Tempo, Loki, Prometheus, and Alertmanager.

## Boundaries

- Source owners remain authoritative for business state and recovery controls.
- `praxis-monitoring` stores only tenant-scoped acknowledgements, append-only operator notes, maintenance windows, and idempotency receipts.
- Metrics, traces, logs, alerts, prompts, code, tool payloads, provider bodies, credentials, and owner business records are not copied into the application database.
- Unknown, stale, and not-configured signals remain explicit; they never become zero or healthy.
- The service exposes one application listener. `/live`, `/ready`, product APIs, and the signed Console frontend module share that listener.

## Layout

```text
backend/
  cmd/runtime/                 # the only process entrypoint
  internal/domain/             # monitoring and operator-state domain types
  internal/handlers/           # use cases and ports
  internal/httpapi/            # product and frontend-module transports
  internal/runtimebindings/    # SQL and remote-observation adapters
  internal/composition/        # database, identity, target and HTTP assembly
frontend/                      # source-owned Console module
docs/ui-design/                # product and interaction design evidence
```

Local development and deployment use one dedicated PostgreSQL database with a least-privilege service role. SQLite, MySQL, and explicit TiDB profiles remain portability adapters behind the same typed database boundary, but they are not runtime defaults.

## Runtime contract

The only listener is `31951`. Product APIs, the signed Console module, browser Identity callbacks, health, protected Metrics, and the typed snapshot route all use that listener.

Required configuration:

- `IDENTITY_ENDPOINT`, `IDENTITY_ISSUER`, and `PRAXIS_IDENTITY_CATALOG_TENANT_ID` bind the global Human Identity application.
- `IDENTITY_BROWSER_APPLICATION_CREDENTIAL` or its file variant is used only by the Domainry Identity browser binding.
- `PRAXIS_MONITORING_WORKLOAD_KEY_ID` and `PRAXIS_MONITORING_WORKLOAD_PRIVATE_KEY_FILE` exchange short-lived, tenant-bound Service Principal tokens. Static service access tokens are rejected.
- `PRAXIS_IDENTITY_RUNTIME_ISSUER` pins the issuer of incoming Workload Service Principal tokens. Source its value from the same deployment setting as the Identity Runtime.
- `PRAXIS_MONITORING_SERVICE_TRUST_BUNDLE_FILE` verifies incoming short-lived tokens for `/metrics` and `/internal/monitoring/v2/*`.
- `PRAXIS_MONITORING_TARGETS_FILE` is an optional non-writable JSON registry, deployed as `0440` or stricter. It contains no credential. Each target declares `target_id`, an exact endpoint, an Audience, an explicit `metrics_enabled` decision, and `public`, `private_service`, development-only `private_service_development`, or development-only loopback scope. Plain HTTP is accepted only when development mode and an explicit development scope are both set; production and ordinary private/public targets require HTTPS. The endpoint may end in one canonical Source Owner root such as `/console`; escaped, trailing-slash, multi-segment, query, fragment, credential, and redirect variants are rejected before startup. The collector then appends only the SDK-owned monitoring route, so browser input can never select a target path. `metrics_enabled` may be true only after that Owner publishes an installation-level, identifier-free metrics projection; a Tenant snapshot must not be scraped as global evidence.
- The single `praxis-monitoring` process runs the Prometheus credential refresher as a background worker. The worker still uses the isolated `praxis-prometheus-scraper` Workload Key and may request only `monitoring.metrics/read` for explicitly enabled targets. It atomically rotates owner-private token files in `PRAXIS_PROMETHEUS_SCRAPE_CREDENTIALS_DIR`; Prometheus reads the file on every scrape. Prometheus receives neither Workload private key nor Snapshot/catalog grants. The main `praxis-monitoring` Workload retains Snapshot and catalog grants but no Source Owner metrics grants.
- `PRAXIS_MONITORING_GRAFANA_REGISTRY_FILE` is an optional `0600` tenant registry for server-owned expert links. Each tenant maps to one fixed Grafana public base URL, Grafana organization, Tempo UID, and Loki UID. The file contains no Grafana credential. A missing tenant profile returns `not_configured` instead of falling back to another tenant.
- `PRAXIS_MONITORING_ALERTMANAGER_REGISTRY_FILE` is an optional `0600` tenant registry for active-alert reads and fingerprint validation. Production profiles must name an authenticated Audience; Praxis Monitoring exchanges its Workload Key for a short-lived, tenant-bound Service Principal token on every read. Only a development-mode loopback profile may omit the Audience.
- `PRAXIS_MONITORING_PROMETHEUS_REGISTRY_FILE` is an optional `0600` tenant registry for the fixed six-component pipeline read. Production profiles must name an authenticated tenant-enforcing Prometheus gateway Audience. Browser input never selects the endpoint, tenant, job, or PromQL expression.
- `PRAXIS_MONITORING_MANAGEMENT_ORIGINS` is a comma-separated exact Console Origin allowlist. Wildcards and reflected Origins are not supported.

The Grafana registry has this strict shape:

```json
{
  "maximum_window_seconds": 21600,
  "tenants": [
    {
      "tenant_id": "tenant-a",
      "public_base_url": "https://grafana.example.com",
      "organization_id": 12,
      "tempo_datasource_uid": "tempo_tenant_a",
      "loki_datasource_uid": "loki_tenant_a"
    }
  ]
}
```

The Source Owner target registry uses this strict shape:

```json
{
  "targets": [
    {
      "target_id": "console",
      "endpoint": "https://console.example.com/console",
      "audience": "praxis-console",
      "network_scope": "public",
      "metrics_enabled": true
    }
  ]
}
```

The current production-safe metrics allowlist contains Console only. Identity,
Gateway, Guard, Usage, and Secret remain `metrics_enabled=false` until their
`/metrics` handlers are separated from Tenant snapshots and proven to publish
installation-level low-cardinality facts. This does not disable their protected
Tenant Snapshot collection.

The selected Grafana organization and its provisioned data sources must enforce the same tenant boundary through SSO and backend tenant headers. The generated URL grants no access by itself. The browser cannot provide `orgId`, a datasource UID, TraceQL, or LogQL; it only supplies a W3C trace ID, an observed service key, and a time window capped by the registry and the hard six-hour limit.

The Alertmanager registry has this strict shape:

```json
{
  "tenants": [
    {
      "tenant_id": "tenant-a",
      "endpoint": "https://alertmanager-gateway.internal.example",
      "audience": "praxis-alertmanager",
      "network_scope": "private_service"
    }
  ]
}
```

The production endpoint is an authenticated tenant-enforcing gateway in front of Alertmanager, not a browser-visible native Alertmanager listener. The Human Principal tenant selects the registry profile; no tenant, matcher, filter, endpoint, or query is accepted from the browser. The adapter reads only the bounded v2 active-alert response and exports an allowlist of `fingerprint`, `alertname`, `owner`, optional `service`, `severity`, `business_impact`, state, and timestamps. It discards annotations, arbitrary labels, receivers, and generator URLs. Missing configuration is `not_configured`; network, identity, schema, or upstream failures are `unavailable`, never an empty healthy alert list.

The Prometheus pipeline registry has this strict shape:

```json
{
  "freshness_seconds": 90,
  "tenants": [
    {
      "tenant_id": "tenant-a",
      "endpoint": "https://prometheus-gateway.internal.example",
      "audience": "praxis-prometheus",
      "network_scope": "private_service",
      "jobs": {
        "prometheus": "prometheus",
        "alertmanager": "alertmanager",
        "collector": "otel-collector",
        "tempo": "tempo",
        "loki": "loki",
        "grafana": "grafana"
      }
    }
  ]
}
```

The server exchanges the exact `monitoring.pipeline/read` grant and posts one fixed instant query to `/api/v1/query`. It takes the minimum `up` value for each of the six configured jobs and checks the oldest actual scrape timestamp in each job against the freshness threshold. The response is capped at 256 KiB and 16 series, must be an exact warning-free vector contract, and is reduced to `healthy`, `unavailable`, or `unknown` plus an observation time. Missing jobs and stale samples remain `unknown`; they never become healthy. PromQL, endpoint details, credentials, arbitrary labels, warnings, infos, and raw Prometheus responses are never returned to the browser or stored in the application database.

Alert acknowledgement and operator notes bind the real 16-character Prometheus fingerprint plus the exact Alertmanager `startsAt` occurrence. Before a first write, the service rechecks that the same tenant still has that exact occurrence; an idempotent retry replays the already committed result before consulting current alert state. Reusing the same label set in a later firing therefore cannot inherit an older acknowledgement or note. Timeline reads are tenant-scoped and occurrence-scoped. Deterministic diagnoses are separate evidence and cannot be acknowledged as Alertmanager alerts.

Management reasons and notes remain plain text rendered only as text nodes. The domain rejects control/script characters and recognizable bearer/API/cloud/model credentials, JWTs, and private-key material before persistence; operator text is not sent to Alertmanager, telemetry, or AI diagnosis. This detector is defense in depth rather than a secret store: operators are instructed not to paste credentials, prompts, code, or tool output. Maintenance timestamps are canonical UTC millisecond strings declared in the management security schema rather than undeclared numeric DTO fields.

Maintenance creation/cancellation and its desired Silence state commit in the same database transaction. A lease-based reconciliation worker creates or deletes only exact, non-regex `owner`, optional `service`, and optional `alertname` matchers. Each managed Silence carries the random maintenance Window ID in a fixed annotation and fixed comment; retries first list and verify that marker, matcher set, creator, and time range, so a crash after Alertmanager accepted the request cannot create duplicate Silences. The operator reason is never sent to Alertmanager. UI state distinguishes `pending`, `delivering`, `retry`, and `applied`; an unsynchronized window is never presented as applied. Alertmanager and the database are not synchronously dual-written from an HTTP request.

Startup requires an injected PostgreSQL `DATABASE_DSN`. `DATABASE_SCHEMA` defaults to `public`. No service starts a second port or opens a second database pool.

Build the backend from `backend/` with `go build ./...`. Build the source-owned frontend with `npm run build`; it writes a digest-pinned module and `module.json` into the backend embed directory. Tests are intentionally executed only in the final repository-wide acceptance stage.

## 企业模型辅助诊断

故障诊断页点击「AI 分析首要故障」后，服务重新采集首要故障的首条直接证据。只传递诊断码、服务和信号标识、状态、最多 16 项数值及白名单处置提示。模型不接收原始日志、链路、操作备注或告警正文。返回内容仅作建议，点击证据按钮打开本次采集的原始诊断，快照保留确定性判断。禁用、超时、返回结构不符或引用不存在的证据时仍可从原列表查看和记录。

在 Helm 中设置 `monitoring.aiDiagnosis.enabled=true`、`monitoring.aiDiagnosis.gatewayOrigin` 和 `monitoring.aiDiagnosis.existingSecret`。网关地址应为内网可达且证书受信任的 HTTPS 源，不含路径。Helm 使用 `model.publicURL` 生成网关验签所需的公开地址，请求仍只发送到内网地址。独立部署时将 `PRAXIS_LLM_GATEWAY_PUBLIC_ORIGIN` 设为 Gateway 的 HTTPS 调用源，省略时按请求地址签名。确保网络策略允许该连接。Secret 按租户使用 `<tenant_id>.json` 文件，挂载只读。每个 JSON 提供以下字符串字段。

- `tenant_id`、`workspace_id` 指向该租户授权的工作区。
- `route_key`、`route_revision` 指向已发布且允许专用运行身份调用的 OpenAI Chat 路由。建议输出上限至少 768 Token。
- `access_token`、`private_key_pem` 为该工作区短期运行凭据和绑定的 Ed25519 PKCS#8 密钥。由部署方定期原子更新，每次请求重新读取。不要提交到代码库。

其他部署方式可给 Monitoring 挂载相同目录，配置环境变量 `PRAXIS_MONITORING_AI_DIAGNOSIS_ENABLED=true`、`PRAXIS_MONITORING_AI_DIAGNOSIS_ENDPOINT`、`PRAXIS_MONITORING_AI_DIAGNOSIS_RUNTIME_DIR`、`PRAXIS_MONITORING_AI_DIAGNOSIS_NETWORK_SCOPE=private_service` 和 `PRAXIS_MONITORING_AI_DIAGNOSIS_TIMEOUT_SECONDS=10`，留空服务身份的 AUDIENCE。未配置时默认禁用。调用经过工作区权限、网关护栏和用量结算。相同租户、工作区、路由版本与证据可复用短期缓存。

## 服务健康历史

`GET /api/monitoring-management/v1/history?window=24h` 需要 `monitoring.overview.read` 权限。支持 24h（5 分钟）和 7d（30 分钟）。每个时段按服务最后一次上报的健康状态统计服务数，无样本的时段留空。统计值不代表告警次数或请求数。

服务端按当前租户选择 Prometheus 配置并生成固定查询。部署时需允许监控服务访问 Prometheus 的 `POST /api/v1/query_range`。追踪与日志查询可按服务和时间范围生成 Grafana 链接，请求编号可选。
