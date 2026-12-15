import type { I18n } from "./i18n";
import type { MessageKey } from "./locales/types";
import { ApiFailure, type DiagnosisCandidate } from "./project-client";

type GuideKey = Extract<MessageKey, `guide.${string}.check`> extends `guide.${infer K}.check` ? K : never;

export function diagnosisGuide(value: DiagnosisCandidate, i18n: I18n) {
  const { component, code, reasonCode } = value;
  const t = i18n.t;
  const steps = (key: GuideKey, cause?: string, impact?: string) => ({
    cause, impact,
    check: t(`guide.${key}.check`),
    resolve: t(`guide.${key}.resolve`),
    verify: t(`guide.${key}.verify`),
  });

  if (component === "identity.service_token_revocation_window" && code === "capacity.warning") {
    return steps("ttl", t("ttlCause"), t("ttlImpact"));
  }
  if (component === "control.runtime_driver" && code === "dependency.not_configured") {
    return steps("driver", t("driverCause"), t("driverImpact"));
  }
  if (component === "guard.review_queue" && (code === "queue.not_converging" || code === "queue.growing")) {
    return steps("review", code === "queue.not_converging" ? t("reviewCause") : undefined);
  }
  if (component === "control.node_freshness" && (code === "dependency.unavailable" || code === "dependency.degraded")) {
    return steps("node", code === "dependency.unavailable" ? t("nodeCause") : undefined);
  }
  if (code === "capacity.not_configured") return steps("capacity_unknown", t("capacityUnset"), t("unknownCapacityImpact"));
  if (code === "dependency.not_configured") return steps("dependency_unknown", t("notConfigured"), t("optionalImpact"));

  const reason = reasonCode.replace(/^diagnosis\.cause\./, "");
  return steps(hasGuide(reason, i18n) ? reason : "fallback");
}

function hasGuide(reason: string, i18n: I18n): reason is GuideKey {
  return !!i18n.lookup(`guide.${reason}.check`);
}

const apiCodes = new Map<string, MessageKey>([
  ["invalid_response", "invalidResponse"],
  ["monitoring.not_configured", "grafanaNotConfigured"],
  ["monitoring.identity_unavailable", "apiIdentity"],
  ["monitoring.audit_unavailable", "apiAudit"],
  ["monitoring.rate_limit_unavailable", "apiLimit"],
  ["monitoring.origin_forbidden", "apiDenied"],
]);

export function failureMessage(error: unknown, i18n: I18n, write = false, invalidInput: MessageKey = "apiBadRequest"): string {
  const t = i18n.t;
  if (!(error instanceof ApiFailure)) return [t("apiNetwork"), write && t("checkBeforeRetry")].filter(Boolean).join(" ");
  const byStatus: Record<number, MessageKey> = {
    400: invalidInput, 401: "apiSession", 403: "apiDenied", 404: "apiMissing", 409: "conflict", 429: "apiThrottle",
  };
  const key = apiCodes.get(error.code) ?? byStatus[error.status] ?? "apiUnavailable";
  return [
    `HTTP ${error.status}`,
    error.code !== "unavailable" && error.code,
    t(key),
    write && error.status >= 500 && t("checkBeforeRetry"),
    error.requestID && `${t("requestId")} ${error.requestID}`,
  ].filter(Boolean).join(" · ");
}
