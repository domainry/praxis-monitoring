#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)

test -f "$root/backend/go.mod"
test -f "$root/backend/cmd/runtime/main.go"
test ! -d "$root/backend/cmd/scrape-credentials"
test ! -f "$root/go.work"
test ! -d "$root/vendor"

if grep -Eq '^[[:space:]]*replace[[:space:]]' "$root/backend/go.mod"; then
  echo "replace directives are forbidden" >&2
  exit 1
fi

if grep -R -n -E \
  --exclude-dir=.git \
  --exclude-dir=node_modules \
  --exclude='*.js' \
  --exclude='package-lock.json' \
  --exclude='verify-architecture.sh' \
  -- '-----BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY-----|IDENTITY_SERVICE_ACCESS_TOKEN[[:space:]]*=' "$root"; then
  echo "static credentials are forbidden" >&2
  exit 1
fi

if grep -R -n -E 'dangerouslySetInnerHTML|\.innerHTML|localStorage|sessionStorage|document\.cookie' "$root/frontend/src"; then
  echo "unsafe browser sink or credential store is forbidden" >&2
  exit 1
fi
if grep -R -n -E '(^|[^.[:alnum:]_])fetch[[:space:]]*\(|XMLHttpRequest|Authorization|Bearer[[:space:]]' "$root/frontend/src" --include='*.ts' --include='*.tsx'; then
  echo "Monitoring Source Owner frontend must use only the Console request broker and cannot handle credentials" >&2
  exit 1
fi

for source_owner_file in \
  "$root/docs/ui-design/monitoring-operations.md" \
  "$root/frontend/src/index.tsx" \
  "$root/frontend/src/project-client.ts" \
  "$root/frontend/src/locales/en-US.ts" \
  "$root/frontend/src/locales/zh-CN.ts" \
  "$root/frontend/src/locales/ja-JP.ts" \
  "$root/backend/internal/httpapi/browseridentity/routes.go" \
  "$root/backend/internal/httpapi/frontendmodule/routes.go" \
  "$root/backend/internal/httpapi/frontendmodule/assets/module.json" \
  "$root/backend/internal/httpapi/frontendmodule/assets/praxis-monitoring-module.v0.1.1.js"; do
  test -f "$source_owner_file"
done
grep -q 'styles from "./styles.css?inline"' "$root/frontend/src/index.tsx"
grep -q 'ownerService: "praxis-monitoring"' "$root/frontend/src/index.tsx"
grep -q '__PRAXIS_CONSOLE_SOURCE_MODULE_REGISTRY_V1__' "$root/frontend/src/index.tsx"
grep -q 'host.request({' "$root/frontend/src/project-client.ts"
grep -q 'audience: monitoringAudience' "$root/frontend/src/project-client.ts"
grep -q 'browser_session_path.*"/api/monitoring/v1/auth"' "$root/frontend/scripts/write-module-manifest.mjs"
grep -q '//go:embed assets/module.json assets/praxis-monitoring-module.v0.1.1.js' "$root/backend/internal/httpapi/frontendmodule/routes.go"
grep -q 'subtle.ConstantTimeCompare' "$root/backend/internal/httpapi/frontendmodule/routes.go"
grep -q 'Content-Security-Policy' "$root/backend/internal/httpapi/frontendmodule/routes.go"
grep -q 'Cross-Origin-Resource-Policy' "$root/backend/internal/httpapi/frontendmodule/routes.go"
grep -q 'Cache-Control", "no-store"' "$root/backend/internal/httpapi/frontendmodule/routes.go"
grep -q 'max-age=31536000, immutable' "$root/backend/internal/httpapi/frontendmodule/routes.go"

if grep -R -n 'map\[string\]any' "$root/backend/internal/domain/monitoring" "$root/backend/internal/handlers/monitoring"; then
  echo "typed monitoring contracts cannot degrade to untyped maps" >&2
  exit 1
fi
grep -q 'type DiagnosisReport struct' "$root/backend/internal/domain/monitoring/model.go"
grep -q 'PrimaryCandidate \*DiagnosisCandidate' "$root/backend/internal/domain/monitoring/model.go"
grep -q 'DirectEvidence.*json:"direct_evidence"' "$root/backend/internal/domain/monitoring/model.go"
grep -q 'CorrelativeEvidence.*json:"correlative_evidence"' "$root/backend/internal/domain/monitoring/model.go"
grep -q 'type DiagnosisExpertLinkRequest struct' "$root/backend/internal/domain/monitoring/expert_link.go"
grep -q 'BuildDiagnosisExpertLink' "$root/backend/internal/handlers/monitoring/expert_link.go"
grep -q 'readPolicy("monitoring.diagnosis_link.read"' "$root/backend/internal/httpapi/monitoring/policy.go"
grep -q 'path: `${basePath}/diagnosis-links?' "$root/frontend/src/project-client.ts"
if grep -R -n 'json:"diagnoses"\|overview\.diagnoses\|diagnosis\.candidates\[0\]' "$root/backend" "$root/frontend/src" --include='*.go' --include='*.ts' --include='*.tsx'; then
  echo "deterministic diagnosis cannot degrade to a flat array or array-first primary selection" >&2
  exit 1
fi
if grep -A12 'func parseDiagnosisExpertLinkRequest' "$root/backend/internal/httpapi/monitoring/handler.go" | grep -Eq 'service|from_ms|to_ms|trace_id'; then
  echo "diagnosis drill-down must accept only candidate identity and fixed kind" >&2
  exit 1
fi

grep -q 'type ManagementMethod string' "$root/backend/internal/domain/operatorstate/security.go"
if grep -Eq '^[[:space:]]*Method[[:space:]]+string' "$root/backend/internal/domain/operatorstate/security.go"; then
  echo "management audit methods must remain a closed domain type" >&2
  exit 1
fi
if grep -R -n 'var _ = http\.Method' "$root/backend/internal" --include='*.go'; then
  echo "HTTP method imports cannot be retained through dead marker expressions" >&2
  exit 1
fi
grep -q 'policy.Kind != protocol.ManagementEndpointWrite' "$root/backend/internal/httpapi/monitoring/handler.go"
audit_writes=$(grep -c 'insertManagementSecurityEvent(ctx, transaction, successAudit)' "$root/backend/internal/runtimebindings/monitoring/operatorstate/repository.go")
test "$audit_writes" = "4"
receipt_repository="$root/backend/internal/runtimebindings/monitoring/operatorstate/repository.go"
grep -q 'schema.Column("user_id"' "$receipt_repository"
grep -q 'schema.Column("authorization_revision"' "$receipt_repository"
authorization_receipt_checks=$(grep -c 'storedAuthorizationRevision.*principal.AuthorizationRevision' "$receipt_repository")
test "$authorization_receipt_checks" = "3"
grep -q 'ReplayAcknowledgement(context.Context, domain.Principal' "$root/backend/internal/handlers/operatorstate/service.go"
grep -q 'ReplayNote(context.Context, domain.Principal' "$root/backend/internal/handlers/operatorstate/service.go"

grep -q 'value.RawPath != "" || !validSourceOwnerRoot(value.Path)' "$root/backend/internal/runtimebindings/monitoring/targets/collector.go"
grep -q 'strings.Contains(value\[1:\], "/")' "$root/backend/internal/runtimebindings/monitoring/targets/collector.go"
grep -q 'networkScope == "private_service_development"' "$root/backend/internal/runtimebindings/monitoring/targets/collector.go"
grep -q 'MetricsEnabled \*bool.*json:"metrics_enabled"' "$root/backend/internal/runtimebindings/monitoring/targets/collector.go"
grep -q 'ApplicationKey: "praxis-prometheus-scraper"' "$root/backend/internal/composition/runtime.go"
grep -q 'Resource: "monitoring.metrics", Action: "read"' "$root/backend/internal/runtimebindings/monitoring/scrapecredentials/refresher.go"
if grep -R -n -E 'monitoring\.snapshot|permission_catalog' "$root/backend/internal/runtimebindings/monitoring/scrapecredentials"; then
  echo "Prometheus scraper cannot request snapshot or catalog grants" >&2
  exit 1
fi

ports=$(grep -R -h -E 'servicePort[[:space:]]*=' "$root/backend" --include='*.go' | wc -l | tr -d ' ')
test "$ports" = "1"

test -f "$root/docs/praxis-llm-usage-observability-slo.md"
grep -q 'record: praxis:usage:owner_status' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'record: praxis:usage:required_dependency_unavailable' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'record: praxis:usage:slo_success_ratio' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'alert: PraxisUsageObservationMissing' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'alert: PraxisUsageSLOBreaching' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'title": "Usage owner status"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"
grep -q 'title": "Usage accounting SLO"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"
grep -q 'title": "Usage required dependencies"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"

test -f "$root/docs/praxis-llm-guard-observability-slo.md"
grep -q 'record: praxis:guard:owner_status' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'record: praxis:guard:required_dependency_unavailable' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'record: praxis:guard:review_queue_pressure' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'record: praxis:guard:slo_success_ratio' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'alert: PraxisGuardObservationMissing' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'alert: PraxisGuardReviewQueueStalled' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'alert: PraxisGuardSLOBreaching' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'title": "Guard owner status"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"
grep -q 'title": "Guard admission SLO"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"
grep -q 'title": "Guard required dependencies"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"
grep -q 'title": "Guard review queue"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"

test -f "$root/docs/praxis-control-observability-slo.md"
grep -q 'record: praxis:control:owner_status' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'record: praxis:control:required_dependency_unavailable' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'record: praxis:control:command_queue_pressure' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'record: praxis:control:slo_success_ratio' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'alert: PraxisControlObservationMissing' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'alert: PraxisControlCommandQueueStalled' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'alert: PraxisControlSLOBreaching' "$root/deploy/observability/prometheus/praxis-monitoring-rules.yaml"
grep -q 'title": "Control owner status"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"
grep -q 'title": "Control runtime lifecycle SLO"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"
grep -q 'title": "Control required dependencies"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"
grep -q 'title": "Control runtime command queues"' "$root/deploy/observability/grafana/praxis-monitoring-dashboard.json"

test -f "$root/scripts/quality/backend-domain-predicate-gate.go"
GOWORK=off go run "$root/scripts/quality/backend-domain-predicate-gate.go" --project "$root/backend"
