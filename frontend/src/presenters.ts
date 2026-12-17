import type { SLOInput } from "./project-client";
import type { MessageKey } from "./locales/types";
import type { I18n } from "./i18n";

export function formatDuration(seconds: number | undefined, i18n: I18n): string {
  if (seconds === undefined) return "—";
  if (seconds < 60) return `${i18n.number(seconds)} ${i18n.t("seconds")}`;
  if (seconds < 3600) return `${i18n.number(seconds / 60)} ${i18n.t("minutes")}`;
  if (seconds < 86400) return `${i18n.number(seconds / 3600)} ${i18n.t("hours")}`;
  return `${i18n.number(seconds / 86400)} ${i18n.t("days")}`;
}

export function metricName(key: string, i18n: I18n) {
  const suffix = key.slice(key.lastIndexOf(".") + 1);
  return i18n.lookup("metric." + suffix) ?? key;
}

const evidenceLabels: Record<string, MessageKey> = {
  current: "current", configured_limit: "limit", headroom: "headroom", exhaustion_eta_seconds: "horizon",
  depth: "depth", oldest_age_seconds: "oldest", drain_eta_seconds: "drain", latency_seconds: "latency",
  error_ratio: "errorRate", objective: "objective", bad: "badEvents", success_ratio: "successRatio",
};

export function evidenceName(key: string, i18n: I18n): string {
  return Object.hasOwn(evidenceLabels, key) ? i18n.t(evidenceLabels[key]) : i18n.lookup("evidence." + key) ?? key;
}

const units: Record<string, MessageKey> = {
  connections: "unitConnections", requests: "unitRequests", events: "unitEvents",
  commands: "unitCommands", tasks: "unitTasks", messages: "unitMessages", items: "unitItems",
  requests_per_minute: "unitRequestsPerMinute", tokens_per_minute: "unitTokensPerMinute",
  requests_per_second: "unitRequestsPerSecond", seconds: "seconds",
};

export function formatValue(value: number | undefined, unit: string, i18n: I18n): string {
  const label = Object.hasOwn(units, unit) ? i18n.t(units[unit]) : i18n.lookup("unit." + unit) ?? unit;
  return value === undefined ? "—" : `${i18n.number(value)} ${label}`;
}

const signalLabels: Record<string, MessageKey> = {
  evaluated: "statusEvaluated", healthy: "pipelineHealthy", normal: "statusNormal", degraded: "statusDegraded",
  warning: "statusWarning", critical: "statusCritical", info: "statusInfo",
  unknown: "unknown", incomplete: "statusIncomplete", stale: "stale", exhausted: "statusExhausted",
  available: "available", unavailable: "pipelineDown", not_configured: "notConfigured",
  growing: "statusGrowing", stable: "statusStable", converging: "statusDraining",
  not_converging: "statusBlocked", no_sample: "statusNoSample", within_objective: "statusMet",
  below_objective: "statusMissed", active: "statusActive", suppressed: "statusSilenced",
  unprocessed: "statusUnprocessed", clear: "statusClear",
};

export function signalLabel(state: string, i18n: I18n): string {
  return i18n.t(Object.hasOwn(signalLabels, state) ? signalLabels[state] : "unknown");
}

export function sloMetrics(value: SLOInput) {
  if (value.meta.stale || value.meta.availability === "stale") return { state: "stale" } as const;
  if (!value.meta.known || value.meta.availability !== "available") {
    return { state: value.meta.availability === "not_configured" ? "not_configured" : "unknown" } as const;
  }
  if (value.total === 0) return { state: "no_sample" } as const;
  if (value.total === undefined || value.good === undefined || value.objective === undefined) return { state: "unknown" } as const;
  const success = value.good / value.total;
  const burn = value.objective < 1 && value.bad !== undefined ? (value.bad / value.total) / (1 - value.objective) : undefined;
  return { state: success < value.objective ? "below_objective" : "within_objective", success, burn } as const;
}

// Keep filter categories, chart counts and detail labels on the same snapshot semantics.
export function reading(item: {meta: import("./project-client").SignalMeta; state: string}) {
  if (item.meta.stale || item.meta.availability === "stale") return "stale";
  if (item.meta.availability === "not_configured") return "not_configured";
  if (["unavailable","degraded"].includes(item.state)) return item.state;
  return item.meta.known && item.meta.availability === "available" ? item.state : "unknown";
}
