import { monitoringAudience, type PraxisMonitoringHost } from "./contracts";

export type Severity = "critical" | "warning" | "info" | "unknown";
export type Availability = "available" | "unknown" | "stale" | "not_configured";

export type DiagnosisStatus = "healthy" | "degraded" | "critical" | "incomplete";
export type DiagnosisConfidence = "high" | "medium" | "unknown";

export interface DiagnosisReport {
  status: DiagnosisStatus;
  primaryCandidate?: DiagnosisCandidate;
  candidates: DiagnosisCandidate[];
}

export interface DiagnosisCandidate {
  candidateId: string;
  component: string;
  module: string;
  owner: string;
  severity: Severity;
  confidence: DiagnosisConfidence;
  code: string;
  reasonCode: string;
  directEvidence: DiagnosisEvidence[];
  correlativeEvidence: DiagnosisCorrelativeEvidence[];
  exclusions: DiagnosisExclusion[];
  businessImpactCode: string;
  immediateActionCode: string;
  longTermActionCode: string;
  thresholdProfile?: string;
  relatedAlerts: string[];
  traceQuery?: DiagnosisQuery;
  logQuery?: DiagnosisQuery;
  observedAt: string;
}

export interface DiagnosisCorrelativeEvidence {
  alertFingerprint: string;
  alertName: string;
  owner: string;
  service?: string;
  severity: Severity;
  observedAt: string;
}

export interface DiagnosisExclusion {
  code: string;
  relatedCandidateId?: string;
}

export interface DiagnosisQuery {
  owner: string;
  service: string;
  startsAt: string;
  endsAt: string;
}

export type AlertState = "active" | "suppressed" | "unprocessed";

export interface ActiveAlert {
  fingerprint: string;
  alertName: string;
  owner: string;
  service?: string;
  severity: Severity;
  businessImpact?: string;
  state: AlertState;
  startsAt: string;
  updatedAt: string;
  endsAt: string;
}

export interface AlertAcknowledgement {
  acknowledgementID: string;
  alertFingerprint: string;
  alertStartsAt: string;
  reason: string;
  acknowledgedBy: string;
  acknowledgedAt: string;
  version: number;
}

export interface OperatorNote {
  noteID: string;
  alertFingerprint: string;
  alertStartsAt: string;
  body: string;
  createdBy: string;
  createdAt: string;
}

export interface IncidentTimeline {
  acknowledgement?: AlertAcknowledgement;
  notes: OperatorNote[];
}

export interface AlertFeed {
  availability: "available" | "not_configured" | "unavailable";
  checkedAt: string;
  items: ActiveAlert[];
}

export interface PipelineComponent {
  key: "prometheus" | "alertmanager" | "collector" | "tempo" | "loki" | "grafana";
  state: "healthy" | "unavailable" | "unknown";
  observedAt?: string;
}

export interface PipelineSnapshot {
  availability: "available" | "not_configured" | "unavailable";
  checkedAt: string;
  lastSuccessAt?: string;
  dataSource?: string;
  missingComponents?: string[];
  stale?: boolean;
  components: PipelineComponent[];
}

export interface DiagnosisEvidence {
  kind: string;
  key: string;
  state: string;
  availability: Availability;
  source: string;
  unit: string;
  observedAt?: string;
  values: DiagnosisEvidenceValue[];
}

export interface DiagnosisEvidenceValue {
  key: string;
  value: number;
  unit: string;
}

export interface SignalMeta {
  availability: Availability;
  known: boolean;
  stale: boolean;
  observedAt?: string;
  source: string;
  unit: string;
  windowSeconds?: number;
  errorCode?: string;
}

export interface Capacity {
  key: string;
  owner: string;
  resourceKind: string;
  meta: SignalMeta;
  current?: number;
  configuredLimit?: number;
  effectiveLimit?: number;
  headroom?: number;
  utilizationRatio?: number;
  exhaustionETASeconds?: number;
  state: "normal" | "warning" | "critical" | "exhausted" | "unknown";
}

export interface Queue {
  key: string;
  owner: string;
  meta: SignalMeta;
  depth?: number;
  oldestAgeSeconds?: number;
  arrivalRate?: number;
  completionRate?: number;
  drainETASeconds?: number;
  capacityKey?: string;
  state: "converging" | "stable" | "growing" | "not_converging" | "unknown";
}

export interface Dependency {
  key: string;
  owner: string;
  kind: string;
  required: boolean;
  meta: SignalMeta;
  state: "available" | "degraded" | "unavailable" | "unknown" | "not_configured";
  latencySeconds?: number;
  errorRatio?: number;
}

export interface SLOInput {
  key: string;
  owner: string;
  meta: SignalMeta;
  objective?: number;
  total?: number;
  good?: number;
  bad?: number;
}

export interface Overview {
  generatedAt: string;
  status: "healthy" | "degraded" | "critical";
  targetCount: number;
  healthyOwnerCount: number;
  unknownOwnerCount: number;
  diagnosis: DiagnosisReport;
  capacities: Capacity[];
  queues: Queue[];
  dependencies: Dependency[];
  sloInputs: SLOInput[];
  alerts: AlertFeed;
  expertLinksConfigured: boolean;
  pipeline: PipelineSnapshot;
}

export type ExpertLinkKind = "trace" | "logs";

export interface ExpertLinkInput {
  kind: ExpertLinkKind;
  traceID: string;
  service: string;
  startsAt: Date;
  endsAt: Date;
}

export interface ExpertLink {
  kind: ExpertLinkKind;
  url: string;
  startsAt: string;
  endsAt: string;
  generatedAt: string;
}

export class ApiFailure extends Error {
  constructor(readonly status: number, readonly code: string, readonly requestID?: string) {
    super(code);
    this.name = "ApiFailure";
  }
}

const basePath = "/api/monitoring-management/v1";
const identifier = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,190}$/;
const fingerprint = /^[a-f0-9]{16}$/;
export const traceIDPattern = /^(?!0{32}$)[a-f0-9]{32}$/;
const stableKey = /^[a-z][a-z0-9_-]*(?:\.[a-z][a-z0-9_-]*)*$/;
const alertName = /^[A-Za-z][A-Za-z0-9_.:-]{0,190}$/;
const isoDate = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/;
const maximumResponseBytes = 2 << 20;

export async function readOverview(host: PraxisMonitoringHost, signal?: AbortSignal): Promise<Overview> {
  const response = await host.request({
    audience: monitoringAudience,
    path: `${basePath}/overview`,
    init: { method: "GET", headers: { Accept: "application/json" }, signal },
  });
  return parseOverview(await responseJSON(response));
}

export async function readExpertLink(host: PraxisMonitoringHost, input: ExpertLinkInput, signal?: AbortSignal): Promise<ExpertLink> {
  if ((input.kind !== "trace" && input.kind !== "logs") || (input.traceID !== "" && !traceIDPattern.test(input.traceID)) || !stableKey.test(input.service) ||
      !Number.isFinite(input.startsAt.getTime()) || !Number.isFinite(input.endsAt.getTime()) || input.endsAt <= input.startsAt) {
    throw new ApiFailure(400, "invalid_request");
  }
  const parameters = new URLSearchParams({
    kind: input.kind, ...(input.traceID ? {trace_id: input.traceID} : {}), service: input.service,
    from_ms: String(input.startsAt.getTime()), to_ms: String(input.endsAt.getTime()),
  });
  const response = await host.request({
    audience: monitoringAudience,
    path: `${basePath}/expert-links?${parameters.toString()}`,
    init: { method: "GET", headers: { Accept: "application/json" }, signal },
  });
  return parseExpertLink(await responseJSON(response));
}

export async function readDiagnosisLink(host: PraxisMonitoringHost, candidateID: string, kind: ExpertLinkKind, signal?: AbortSignal): Promise<ExpertLink> {
  if (!identifier.test(candidateID) || kind !== "trace" && kind !== "logs") throw new ApiFailure(400, "invalid_request");
  const parameters = new URLSearchParams({ kind, candidate_id: candidateID });
  const response = await host.request({
    audience: monitoringAudience,
    path: `${basePath}/diagnosis-links?${parameters.toString()}`,
    init: { method: "GET", headers: { Accept: "application/json" }, signal },
  });
  return parseExpertLink(await responseJSON(response));
}

export async function acknowledgeAlert(host: PraxisMonitoringHost, alert: ActiveAlert, reason: string, signal?: AbortSignal): Promise<void> {
  if (!fingerprint.test(alert.fingerprint) || !plainText(reason, 1, 512)) throw new ApiFailure(400, "invalid_request");
  const response = await command(host, "/alerts/acknowledgements", {
    alert_fingerprint: alert.fingerprint,
    alert_starts_at: alert.startsAt,
    reason,
  }, signal);
  parseAcknowledgement(await responseJSON(response), alert.fingerprint, alert.startsAt);
}

export async function readIncidentTimeline(host: PraxisMonitoringHost, alert: ActiveAlert, signal?: AbortSignal): Promise<IncidentTimeline> {
  if (!fingerprint.test(alert.fingerprint) || !validDate(alert.startsAt)) throw new ApiFailure(400, "invalid_request");
  const parameters = new URLSearchParams({ alert_fingerprint: alert.fingerprint, alert_starts_at: alert.startsAt });
  const response = await host.request({
    audience: monitoringAudience,
    path: `${basePath}/alerts/incident-timeline?${parameters.toString()}`,
    init: { method: "GET", headers: { Accept: "application/json" }, signal },
  });
  return parseIncidentTimeline(await responseJSON(response), alert.fingerprint, alert.startsAt);
}

export async function appendOperatorNote(host: PraxisMonitoringHost, alert: ActiveAlert, body: string, signal?: AbortSignal): Promise<OperatorNote> {
  if (!fingerprint.test(alert.fingerprint) || !validDate(alert.startsAt) || !plainText(body, 1, 2000)) throw new ApiFailure(400, "invalid_request");
  const response = await command(host, "/incidents/notes", {
    alert_fingerprint: alert.fingerprint,
    alert_starts_at: alert.startsAt,
    body,
  }, signal);
  return parseOperatorNote(await responseJSON(response), alert.fingerprint, alert.startsAt);
}

export interface MaintenanceInput {
  owner: string;
  serviceName: string;
  alertName: string;
  reason: string;
  startsAt: Date;
  endsAt: Date;
}

export interface MaintenanceWindow {
  windowID: string;
  owner: string;
  serviceName?: string;
  alertName?: string;
  reason: string;
  startsAt: string;
  endsAt: string;
  createdBy: string;
  createdAt: string;
  cancelledAt?: string;
  status: "scheduled" | "active" | "ended" | "cancelled";
  version: number;
  silenceState: "pending" | "delivering" | "retry" | "applied";
  syncAttempt: number;
  syncErrorCode?: string;
}

export async function createMaintenance(host: PraxisMonitoringHost, input: MaintenanceInput, signal?: AbortSignal): Promise<void> {
  if (!stableKey.test(input.owner) || input.serviceName !== "" && !stableKey.test(input.serviceName) ||
	      input.alertName !== "" && !alertName.test(input.alertName) || !plainText(input.reason, 1, 512) ||
      !Number.isFinite(input.startsAt.getTime()) || !Number.isFinite(input.endsAt.getTime()) || input.endsAt <= input.startsAt) {
    throw new ApiFailure(400, "invalid_request");
  }
  const response = await command(host, "/maintenance-windows", {
    owner: input.owner, service_name: input.serviceName, alert_name: input.alertName, reason: input.reason,
    starts_at: input.startsAt.toISOString(), ends_at: input.endsAt.toISOString(),
  }, signal);
  parseMaintenance(await responseJSON(response));
}

export interface MaintenanceWindowPage {
  items: MaintenanceWindow[];
  total: number;
  page: number;
  pageSize: number;
}

export async function readMaintenance(host: PraxisMonitoringHost, page = 1, pageSize = 20, signal?: AbortSignal): Promise<MaintenanceWindowPage> {
  if (!positiveInteger(page) || !positiveInteger(pageSize) || pageSize > 100) throw new ApiFailure(400, "invalid_request");
  const parameters = new URLSearchParams({ page: String(page), page_size: String(pageSize) });
  const response = await host.request({
    audience: monitoringAudience,
    path: `${basePath}/maintenance-windows?${parameters.toString()}`,
    init: { method: "GET", headers: { Accept: "application/json" }, signal },
  });
  const value = await responseJSON(response);
  if (!isRecord(value) || !exactKeys(value, ["items", "total", "page", "page_size"]) || !boundedArray(value.items, 100) ||
      !nonNegativeInteger(value.total) || !positiveInteger(value.page) || !positiveInteger(value.page_size)) invalidResponse();
  return {
    items: value.items.map(parseMaintenance),
    total: value.total as number,
    page: value.page as number,
    pageSize: value.page_size as number,
  };
}

export async function cancelMaintenance(host: PraxisMonitoringHost, value: MaintenanceWindow, signal?: AbortSignal): Promise<MaintenanceWindow> {
  if (!identifier.test(value.windowID) || !positiveInteger(value.version)) throw new ApiFailure(400, "invalid_request");
  const response = await host.request({
    audience: monitoringAudience,
    path: `${basePath}/maintenance-windows/cancel`,
    init: {
      method: "POST",
      headers: {
        Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": crypto.randomUUID(), "If-Match": String(value.version),
      },
      body: JSON.stringify({ window_id: value.windowID }),
      signal,
    },
  });
  return parseMaintenance(await responseJSON(response));
}

async function command(host: PraxisMonitoringHost, path: string, body: Record<string, unknown>, signal?: AbortSignal): Promise<Response> {
  return host.request({
    audience: monitoringAudience,
    path: `${basePath}${path}`,
    init: {
      method: "POST",
      headers: { Accept: "application/json", "Content-Type": "application/json", "Idempotency-Key": crypto.randomUUID() },
      body: JSON.stringify(body),
      signal,
    },
  });
}

async function responseJSON(response: Response): Promise<unknown> {
  if (!response.ok) {
    let code = "unavailable";
    let requestID = response.headers.get("X-Request-ID");
    try {
      const body = await boundedJSON(response);
      if (isRecord(body)) {
        if (typeof body.code === "string" && body.code.length <= 128 && stableKey.test(body.code)) code = body.code;
        if (typeof body.request_id === "string" && identifier.test(body.request_id)) requestID = body.request_id;
      }
    } catch { /* Proxy errors can have an empty or non-JSON body. */ }
    throw new ApiFailure(response.status, code, requestID && identifier.test(requestID) ? requestID : undefined);
  }
  return boundedJSON(response);
}

async function boundedJSON(response: Response): Promise<unknown> {
  const contentType = response.headers.get("Content-Type")?.split(";", 1)[0]?.trim().toLowerCase();
  if (contentType !== "application/json") invalidResponse();
  const declared = Number(response.headers.get("Content-Length"));
  if (Number.isFinite(declared) && declared > maximumResponseBytes) invalidResponse();
  const text = await response.text();
  if (new TextEncoder().encode(text).byteLength > maximumResponseBytes) invalidResponse();
  try { return JSON.parse(text) as unknown; } catch { invalidResponse(); }
}

function parseOverview(value: unknown): Overview {
  const keys = ["generated_at", "status", "target_count", "healthy_owner_count", "unknown_owner_count", "diagnosis", "capacities", "queues", "dependencies", "slo_inputs", "alerts", "pipeline", "expert_links_configured"];
  if (!isRecord(value) || !exactKeys(value, keys) || !validDate(value.generated_at) || typeof value.expert_links_configured !== "boolean" ||
      (value.status !== "healthy" && value.status !== "degraded" && value.status !== "critical") ||
      !nonNegativeInteger(value.target_count) || !nonNegativeInteger(value.healthy_owner_count) || !nonNegativeInteger(value.unknown_owner_count) ||
      !boundedArray(value.capacities, 2048) || !boundedArray(value.queues, 2048) ||
      !boundedArray(value.dependencies, 2048) || !boundedArray(value.slo_inputs, 2048)) invalidResponse();
  return {
    generatedAt: value.generated_at as string, status: value.status,
    targetCount: value.target_count as number, healthyOwnerCount: value.healthy_owner_count as number, unknownOwnerCount: value.unknown_owner_count as number,
    diagnosis: parseDiagnosisReport(value.diagnosis), capacities: value.capacities.map(parseCapacity),
    queues: value.queues.map(parseQueue), dependencies: value.dependencies.map(parseDependency), sloInputs: value.slo_inputs.map(parseSLOInput),
    alerts: parseAlertFeed(value.alerts),
    expertLinksConfigured: value.expert_links_configured,
    pipeline: parsePipeline(value.pipeline),
  };
}

function parsePipeline(value: unknown): PipelineSnapshot {
  if (!isRecord(value) || !onlyKeys(value, ["availability", "checked_at", "components", "last_success_at", "data_source", "missing_components", "stale"]) ||
      !hasKeys(value, ["availability", "checked_at", "components"]) ||
      !["available", "not_configured", "unavailable"].includes(String(value.availability)) || !validDate(value.checked_at) ||
      !boundedArray(value.components, 6) || value.components.length !== 6) invalidResponse();
  if (Object.hasOwn(value, "last_success_at") && !validDate(value.last_success_at)) invalidResponse();
  if (Object.hasOwn(value, "data_source") && typeof value.data_source !== "string") invalidResponse();
  if (Object.hasOwn(value, "missing_components") && (!Array.isArray(value.missing_components) || value.missing_components.some((item) => typeof item !== "string"))) invalidResponse();
  if (Object.hasOwn(value, "stale") && typeof value.stale !== "boolean") invalidResponse();
  const components = value.components.map(parsePipelineComponent);
  if (new Set(components.map((component) => component.key)).size !== 6 ||
      value.availability !== "available" && components.some((component) => component.state !== "unknown")) invalidResponse();
  return {
    availability: value.availability as PipelineSnapshot["availability"],
    checkedAt: value.checked_at as string,
    ...(typeof value.last_success_at === "string" ? { lastSuccessAt: value.last_success_at } : {}),
    ...(typeof value.data_source === "string" ? { dataSource: value.data_source } : {}),
    ...(Array.isArray(value.missing_components) ? { missingComponents: value.missing_components as string[] } : {}),
    ...(typeof value.stale === "boolean" ? { stale: value.stale } : {}),
    components,
  };
}

function parsePipelineComponent(value: unknown): PipelineComponent {
  if (!isRecord(value) || !onlyKeys(value, ["key", "state", "observed_at"]) || !hasKeys(value, ["key", "state"]) ||
      !["prometheus", "alertmanager", "collector", "tempo", "loki", "grafana"].includes(String(value.key)) ||
      !["healthy", "unavailable", "unknown"].includes(String(value.state)) ||
      (value.state === "unknown" ? Object.hasOwn(value, "observed_at") : !validDate(value.observed_at))) invalidResponse();
  return {
    key: value.key as PipelineComponent["key"], state: value.state as PipelineComponent["state"],
    ...(typeof value.observed_at === "string" ? { observedAt: value.observed_at } : {}),
  };
}

function parseExpertLink(value: unknown): ExpertLink {
  if (!isRecord(value) || !exactKeys(value, ["kind", "url", "starts_at", "ends_at", "generated_at"]) ||
      (value.kind !== "trace" && value.kind !== "logs") || typeof value.url !== "string" || value.url.length > 8192 ||
      !validDate(value.starts_at) || !validDate(value.ends_at) || !validDate(value.generated_at)) invalidResponse();
  let target: URL;
  try { target = new URL(value.url); } catch { invalidResponse(); }
  const loopback = target.hostname === "localhost" || target.hostname === "127.0.0.1" || target.hostname === "[::1]";
  if ((target.protocol !== "https:" && !(target.protocol === "http:" && loopback)) || target.username !== "" || target.password !== "" ||
      !target.pathname.endsWith("/explore") || target.hash !== "" || target.searchParams.get("schemaVersion") !== "1" ||
      !target.searchParams.has("panes") || !target.searchParams.has("orgId") || [...target.searchParams.keys()].length !== 3 ||
      [...target.searchParams.keys()].some((key) => !["panes", "schemaVersion", "orgId"].includes(key))) invalidResponse();
  return {
    kind: value.kind, url: value.url, startsAt: value.starts_at as string,
    endsAt: value.ends_at as string, generatedAt: value.generated_at as string,
  };
}

function parseDiagnosisReport(value: unknown): DiagnosisReport {
  if (!isRecord(value) || !onlyKeys(value, ["status", "primary_candidate", "candidates"]) || !hasKeys(value, ["status", "candidates"]) ||
      !["healthy", "degraded", "critical", "incomplete"].includes(String(value.status)) || !boundedArray(value.candidates, 1024)) invalidResponse();
  const candidates = value.candidates.map(parseDiagnosisCandidate);
  if (new Set(candidates.map((candidate) => candidate.candidateId)).size !== candidates.length) invalidResponse();
  const primaryCandidate = Object.hasOwn(value, "primary_candidate") ? parseDiagnosisCandidate(value.primary_candidate) : undefined;
  const status = value.status as DiagnosisStatus;
  if (status === "healthy" && (candidates.length !== 0 || primaryCandidate !== undefined) ||
      status === "incomplete" && (candidates.length === 0 || primaryCandidate !== undefined) ||
      (status === "critical" || status === "degraded") && primaryCandidate === undefined) invalidResponse();
  if (primaryCandidate !== undefined) {
    const canonical = candidates.find((candidate) => candidate.candidateId === primaryCandidate.candidateId);
    if (canonical === undefined || JSON.stringify(canonical) !== JSON.stringify(primaryCandidate) || primaryCandidate.exclusions.length !== 0 || primaryCandidate.confidence === "unknown") invalidResponse();
  }
  return { status, ...(primaryCandidate === undefined ? {} : { primaryCandidate }), candidates };
}

function parseDiagnosisCandidate(value: unknown): DiagnosisCandidate {
  if (!isRecord(value)) invalidResponse();
  const allowed = ["candidate_id", "component", "module", "owner", "severity", "confidence", "code", "reason_code", "direct_evidence", "correlative_evidence", "exclusions", "business_impact_code", "immediate_action_code", "long_term_action_code", "threshold_profile", "related_alerts", "trace_query", "log_query", "observed_at"];
  const required = ["candidate_id", "component", "module", "owner", "severity", "confidence", "code", "reason_code", "direct_evidence", "correlative_evidence", "exclusions", "business_impact_code", "immediate_action_code", "long_term_action_code", "related_alerts", "observed_at"];
  if (!onlyKeys(value, allowed) || !hasKeys(value, required) || !identifier.test(String(value.candidate_id)) ||
      !stableKey.test(String(value.component)) || !stableKey.test(String(value.module)) || !stableKey.test(String(value.owner)) ||
      !["critical", "warning", "info", "unknown"].includes(String(value.severity)) || !["high", "medium", "unknown"].includes(String(value.confidence)) ||
      !stableKey.test(String(value.code)) || !stableKey.test(String(value.reason_code)) || !stableKey.test(String(value.business_impact_code)) ||
      !stableKey.test(String(value.immediate_action_code)) || !stableKey.test(String(value.long_term_action_code)) ||
      Object.hasOwn(value, "threshold_profile") && !stableKey.test(String(value.threshold_profile)) ||
      !boundedArray(value.direct_evidence, 8) || value.direct_evidence.length === 0 || !boundedArray(value.correlative_evidence, 64) ||
      !boundedArray(value.exclusions, 8) || !boundedArray(value.related_alerts, 64) ||
      !value.related_alerts.every((item) => typeof item === "string" && fingerprint.test(item)) ||
      new Set(value.related_alerts).size !== value.related_alerts.length || !validDate(value.observed_at)) invalidResponse();
  const directEvidence = value.direct_evidence.map(parseDiagnosisEvidence);
  const correlativeEvidence = value.correlative_evidence.map(parseDiagnosisCorrelativeEvidence);
  const exclusions = value.exclusions.map(parseDiagnosisExclusion);
  if (correlativeEvidence.map((item) => item.alertFingerprint).join("\u0000") !== value.related_alerts.join("\u0000")) invalidResponse();
  return {
    candidateId: value.candidate_id as string, component: value.component as string, module: value.module as string, owner: value.owner as string,
    severity: value.severity as Severity, confidence: value.confidence as DiagnosisConfidence, code: value.code as string, reasonCode: value.reason_code as string,
    directEvidence, correlativeEvidence, exclusions, businessImpactCode: value.business_impact_code as string,
    immediateActionCode: value.immediate_action_code as string, longTermActionCode: value.long_term_action_code as string,
    relatedAlerts: value.related_alerts as string[], observedAt: value.observed_at as string,
    ...(typeof value.threshold_profile === "string" ? { thresholdProfile: value.threshold_profile } : {}),
    ...(Object.hasOwn(value, "trace_query") ? { traceQuery: parseDiagnosisQuery(value.trace_query) } : {}),
    ...(Object.hasOwn(value, "log_query") ? { logQuery: parseDiagnosisQuery(value.log_query) } : {}),
  };
}

function parseDiagnosisCorrelativeEvidence(value: unknown): DiagnosisCorrelativeEvidence {
  if (!isRecord(value) || !onlyKeys(value, ["alert_fingerprint", "alert_name", "owner", "service", "severity", "observed_at"]) ||
      !hasKeys(value, ["alert_fingerprint", "alert_name", "owner", "severity", "observed_at"]) ||
      !fingerprint.test(String(value.alert_fingerprint)) || !alertName.test(String(value.alert_name)) || !stableKey.test(String(value.owner)) ||
      Object.hasOwn(value, "service") && !stableKey.test(String(value.service)) ||
      !["critical", "warning", "info", "unknown"].includes(String(value.severity)) || !validDate(value.observed_at)) invalidResponse();
  return {
    alertFingerprint: value.alert_fingerprint as string, alertName: value.alert_name as string, owner: value.owner as string,
    severity: value.severity as Severity, observedAt: value.observed_at as string,
    ...(typeof value.service === "string" ? { service: value.service } : {}),
  };
}

function parseDiagnosisExclusion(value: unknown): DiagnosisExclusion {
  if (!isRecord(value) || !onlyKeys(value, ["code", "related_candidate_id"]) || !hasKeys(value, ["code"]) ||
      !stableKey.test(String(value.code)) || Object.hasOwn(value, "related_candidate_id") && !identifier.test(String(value.related_candidate_id))) invalidResponse();
  return { code: value.code as string, ...(typeof value.related_candidate_id === "string" ? { relatedCandidateId: value.related_candidate_id } : {}) };
}

function parseDiagnosisQuery(value: unknown): DiagnosisQuery {
  if (!isRecord(value) || !exactKeys(value, ["owner", "service", "starts_at", "ends_at"]) ||
      !stableKey.test(String(value.owner)) || !stableKey.test(String(value.service)) || !validDate(value.starts_at) || !validDate(value.ends_at) ||
      Date.parse(value.ends_at as string) <= Date.parse(value.starts_at as string)) invalidResponse();
  return { owner: value.owner as string, service: value.service as string, startsAt: value.starts_at as string, endsAt: value.ends_at as string };
}

function parseAlertFeed(value: unknown): AlertFeed {
  if (!isRecord(value) || !exactKeys(value, ["availability", "checked_at", "items"]) ||
      !["available", "not_configured", "unavailable"].includes(String(value.availability)) || !validDate(value.checked_at) ||
      !boundedArray(value.items, 2048) || value.availability !== "available" && value.items.length !== 0) invalidResponse();
  return {
    availability: value.availability as AlertFeed["availability"], checkedAt: value.checked_at as string,
    items: value.items.map(parseActiveAlert),
  };
}

function parseActiveAlert(value: unknown): ActiveAlert {
  const allowed = ["fingerprint", "alert_name", "owner", "service", "severity", "business_impact", "state", "starts_at", "updated_at", "ends_at"];
  const required = ["fingerprint", "alert_name", "owner", "severity", "state", "starts_at", "updated_at", "ends_at"];
  if (!isRecord(value) || !onlyKeys(value, allowed) || !hasKeys(value, required) || !fingerprint.test(String(value.fingerprint)) ||
      !alertName.test(String(value.alert_name)) || !stableKey.test(String(value.owner)) ||
      (Object.hasOwn(value, "service") && !stableKey.test(String(value.service))) ||
      (Object.hasOwn(value, "business_impact") && !stableKey.test(String(value.business_impact))) ||
      !["critical", "warning", "info", "unknown"].includes(String(value.severity)) ||
      !["active", "suppressed", "unprocessed"].includes(String(value.state)) ||
      !validDate(value.starts_at) || !validDate(value.updated_at) || !validDate(value.ends_at)) invalidResponse();
  return {
    fingerprint: value.fingerprint as string, alertName: value.alert_name as string, owner: value.owner as string,
    severity: value.severity as Severity, state: value.state as AlertState,
    startsAt: value.starts_at as string, updatedAt: value.updated_at as string, endsAt: value.ends_at as string,
    ...(typeof value.service === "string" ? { service: value.service } : {}),
    ...(typeof value.business_impact === "string" ? { businessImpact: value.business_impact } : {}),
  };
}

function parseIncidentTimeline(value: unknown, alertFingerprint: string, alertStartsAt: string): IncidentTimeline {
  if (!isRecord(value) || !onlyKeys(value, ["acknowledgement", "notes"]) || !hasKeys(value, ["notes"]) || !boundedArray(value.notes, 100)) invalidResponse();
  const result: IncidentTimeline = {
    ...(Object.hasOwn(value, "acknowledgement") ? { acknowledgement: parseAcknowledgement(value.acknowledgement, alertFingerprint, alertStartsAt) } : {}),
    notes: value.notes.map((note) => parseOperatorNote(note, alertFingerprint, alertStartsAt)),
  };
  if (new Set(result.notes.map((note) => note.noteID)).size !== result.notes.length ||
      result.notes.some((note, index) => index > 0 && Date.parse(note.createdAt) > Date.parse(result.notes[index - 1]!.createdAt))) invalidResponse();
  return result;
}

function parseAcknowledgement(value: unknown, alertFingerprint: string, alertStartsAt: string): AlertAcknowledgement {
  if (!isRecord(value) || !exactKeys(value, ["acknowledgement_id", "alert_fingerprint", "alert_starts_at", "reason", "acknowledged_by", "acknowledged_at", "version"]) ||
      !identifier.test(String(value.acknowledgement_id)) || value.alert_fingerprint !== alertFingerprint || value.alert_starts_at !== alertStartsAt ||
      !validDate(value.alert_starts_at) || !plainText(value.reason, 1, 512) || !identifier.test(String(value.acknowledged_by)) ||
      !validDate(value.acknowledged_at) || !positiveInteger(value.version)) invalidResponse();
  return {
    acknowledgementID: value.acknowledgement_id as string, alertFingerprint, alertStartsAt,
    reason: value.reason as string, acknowledgedBy: value.acknowledged_by as string,
    acknowledgedAt: value.acknowledged_at as string, version: value.version as number,
  };
}

function parseOperatorNote(value: unknown, alertFingerprint: string, alertStartsAt: string): OperatorNote {
  if (!isRecord(value) || !exactKeys(value, ["note_id", "alert_fingerprint", "alert_starts_at", "body", "created_by", "created_at"]) ||
      !identifier.test(String(value.note_id)) || value.alert_fingerprint !== alertFingerprint || value.alert_starts_at !== alertStartsAt ||
      !validDate(value.alert_starts_at) || !plainText(value.body, 1, 2000) || !identifier.test(String(value.created_by)) || !validDate(value.created_at)) invalidResponse();
  return {
    noteID: value.note_id as string, alertFingerprint, alertStartsAt, body: value.body as string,
    createdBy: value.created_by as string, createdAt: value.created_at as string,
  };
}

function parseDiagnosisEvidence(value: unknown): DiagnosisEvidence {
  if (!isRecord(value)) invalidResponse();
  const allowed = ["kind", "key", "state", "availability", "source", "unit", "observed_at", "values"];
  if (!onlyKeys(value, allowed) || !hasKeys(value, ["kind", "key", "state", "availability", "source", "unit", "values"]) ||
      !stableKey.test(String(value.kind)) || !stableKey.test(String(value.key)) || !stableKey.test(String(value.state)) ||
      !["available", "unknown", "stale", "not_configured"].includes(String(value.availability)) ||
      !stableKey.test(String(value.source)) || !stableKey.test(String(value.unit)) ||
      (Object.hasOwn(value, "observed_at") && !validDate(value.observed_at)) || !boundedArray(value.values, 16)) invalidResponse();
  return {
    kind: value.kind as string, key: value.key as string, state: value.state as string, availability: value.availability as Availability,
    source: value.source as string, unit: value.unit as string,
    ...(typeof value.observed_at === "string" ? { observedAt: value.observed_at } : {}), values: value.values.map(parseDiagnosisEvidenceValue),
  };
}

function parseDiagnosisEvidenceValue(value: unknown): DiagnosisEvidenceValue {
  if (!isRecord(value) || !exactKeys(value, ["key", "value", "unit"]) || !stableKey.test(String(value.key)) ||
      typeof value.value !== "number" || !Number.isFinite(value.value) || !stableKey.test(String(value.unit))) invalidResponse();
  return { key: value.key as string, value: value.value, unit: value.unit as string };
}

function parseMeta(value: unknown): SignalMeta {
  if (!isRecord(value)) invalidResponse();
  const allowed = ["availability", "known", "stale", "observed_at", "source", "unit", "window_seconds", "error_code"];
  if (!onlyKeys(value, allowed) || !hasKeys(value, ["availability", "known", "stale", "source", "unit"]) ||
      !["available", "unknown", "stale", "not_configured"].includes(String(value.availability)) || typeof value.known !== "boolean" || typeof value.stale !== "boolean" ||
      !stableKey.test(String(value.source)) || !stableKey.test(String(value.unit)) ||
      (Object.hasOwn(value, "observed_at") && !validDate(value.observed_at)) ||
      (Object.hasOwn(value, "window_seconds") && !nonNegativeInteger(value.window_seconds)) ||
      (Object.hasOwn(value, "error_code") && !stableKey.test(String(value.error_code)))) invalidResponse();
  return {
    availability: value.availability as Availability, known: value.known, stale: value.stale, source: value.source as string, unit: value.unit as string,
    ...(typeof value.observed_at === "string" ? { observedAt: value.observed_at } : {}),
    ...(typeof value.window_seconds === "number" ? { windowSeconds: value.window_seconds } : {}),
    ...(typeof value.error_code === "string" ? { errorCode: value.error_code } : {}),
  };
}

function parseCapacity(value: unknown): Capacity {
  if (!isRecord(value)) invalidResponse();
  const allowed = ["key", "owner", "resource_kind", "meta", "current", "configured_limit", "effective_limit", "reserved", "headroom", "utilization_ratio", "arrival_rate", "completion_rate", "net_growth_rate", "backlog", "oldest_age_seconds", "wait_count_total", "wait_duration_seconds_total", "drain_eta_seconds", "exhaustion_eta_seconds", "state", "threshold_profile"];
  if (!onlyKeys(value, allowed) || !hasKeys(value, ["key", "owner", "resource_kind", "meta", "state", "threshold_profile"]) ||
      !stableKey.test(String(value.key)) || !stableKey.test(String(value.owner)) || !stableKey.test(String(value.resource_kind)) ||
      !["normal", "warning", "critical", "exhausted", "unknown"].includes(String(value.state)) || !stableKey.test(String(value.threshold_profile))) invalidResponse();
  numericFields(value, ["current", "configured_limit", "effective_limit", "reserved", "headroom", "utilization_ratio", "arrival_rate", "completion_rate", "backlog", "oldest_age_seconds", "wait_count_total", "wait_duration_seconds_total", "drain_eta_seconds", "exhaustion_eta_seconds"]);
  if (Object.hasOwn(value, "net_growth_rate") && (typeof value.net_growth_rate !== "number" || !Number.isFinite(value.net_growth_rate))) invalidResponse();
  return {
    key: value.key as string, owner: value.owner as string, resourceKind: value.resource_kind as string, meta: parseMeta(value.meta), state: value.state as Capacity["state"],
    ...numberProperties(value, { current: "current", configuredLimit: "configured_limit", effectiveLimit: "effective_limit", headroom: "headroom", utilizationRatio: "utilization_ratio", exhaustionETASeconds: "exhaustion_eta_seconds" }),
  };
}

function parseQueue(value: unknown): Queue {
  if (!isRecord(value)) invalidResponse();
  const allowed = ["key", "owner", "meta", "depth", "oldest_age_seconds", "arrival_rate", "completion_rate", "drain_eta_seconds", "capacity_key", "state"];
  if (!onlyKeys(value, allowed) || !hasKeys(value, ["key", "owner", "meta", "state"]) || !stableKey.test(String(value.key)) || !stableKey.test(String(value.owner)) ||
      !["converging", "stable", "growing", "not_converging", "unknown"].includes(String(value.state)) ||
      (Object.hasOwn(value, "capacity_key") && !stableKey.test(String(value.capacity_key)))) invalidResponse();
  numericFields(value, ["depth", "oldest_age_seconds", "arrival_rate", "completion_rate", "drain_eta_seconds"]);
  return {
    key: value.key as string, owner: value.owner as string, meta: parseMeta(value.meta), state: value.state as Queue["state"],
    ...numberProperties(value, { depth: "depth", oldestAgeSeconds: "oldest_age_seconds", arrivalRate: "arrival_rate", completionRate: "completion_rate", drainETASeconds: "drain_eta_seconds" }),
    ...(typeof value.capacity_key === "string" ? { capacityKey: value.capacity_key } : {}),
  };
}

function parseDependency(value: unknown): Dependency {
  if (!isRecord(value) || !onlyKeys(value, ["key", "owner", "kind", "required", "meta", "state", "latency_seconds", "error_ratio"]) ||
      !hasKeys(value, ["key", "owner", "kind", "required", "meta", "state"]) || !stableKey.test(String(value.key)) ||
      !stableKey.test(String(value.owner)) || !stableKey.test(String(value.kind)) || typeof value.required !== "boolean" ||
      !["available", "degraded", "unavailable", "unknown", "not_configured"].includes(String(value.state))) invalidResponse();
  numericFields(value, ["latency_seconds", "error_ratio"]);
  return {
    key: value.key as string, owner: value.owner as string, kind: value.kind as string, required: value.required,
    meta: parseMeta(value.meta), state: value.state as Dependency["state"],
    ...numberProperties(value, { latencySeconds: "latency_seconds", errorRatio: "error_ratio" }),
  };
}

function parseSLOInput(value: unknown): SLOInput {
  if (!isRecord(value) || !onlyKeys(value, ["key", "owner", "meta", "objective", "total", "good", "bad"]) ||
      !hasKeys(value, ["key", "owner", "meta"]) || !stableKey.test(String(value.key)) || !stableKey.test(String(value.owner))) invalidResponse();
  numericFields(value, ["objective", "total", "good", "bad"]);
  if (typeof value.objective === "number" && value.objective > 1) invalidResponse();
  return {
    key: value.key as string, owner: value.owner as string, meta: parseMeta(value.meta),
    ...numberProperties(value, { objective: "objective", total: "total", good: "good", bad: "bad" }),
  };
}

function parseMaintenance(value: unknown): MaintenanceWindow {
  if (!isRecord(value) || !onlyKeys(value, ["window_id", "owner", "service_name", "alert_name", "reason", "starts_at", "ends_at", "created_by", "created_at", "cancelled_at", "status", "version", "silence_state", "sync_attempt", "sync_error_code"]) ||
	      !hasKeys(value, ["window_id", "owner", "reason", "starts_at", "ends_at", "created_by", "created_at", "status", "version", "silence_state", "sync_attempt"]) ||
      !identifier.test(String(value.window_id)) || !stableKey.test(String(value.owner)) ||
      (Object.hasOwn(value, "service_name") && !stableKey.test(String(value.service_name))) ||
	      (Object.hasOwn(value, "alert_name") && !alertName.test(String(value.alert_name))) || !plainText(value.reason, 1, 512) ||
      !validDate(value.starts_at) || !validDate(value.ends_at) || !identifier.test(String(value.created_by)) || !validDate(value.created_at) ||
      (Object.hasOwn(value, "cancelled_at") && !validDate(value.cancelled_at)) ||
	      !["scheduled", "active", "ended", "cancelled"].includes(String(value.status)) || !positiveInteger(value.version) ||
	      !["pending", "delivering", "retry", "applied"].includes(String(value.silence_state)) || !nonNegativeInteger(value.sync_attempt) ||
	      (Object.hasOwn(value, "sync_error_code") && !stableKey.test(String(value.sync_error_code)))) invalidResponse();
	return {
	  windowID: value.window_id as string, owner: value.owner as string, reason: value.reason as string,
	  startsAt: value.starts_at as string, endsAt: value.ends_at as string, createdBy: value.created_by as string,
	  createdAt: value.created_at as string, status: value.status as MaintenanceWindow["status"], version: value.version as number,
	  silenceState: value.silence_state as MaintenanceWindow["silenceState"], syncAttempt: value.sync_attempt as number,
	  ...(typeof value.service_name === "string" ? { serviceName: value.service_name } : {}),
	  ...(typeof value.alert_name === "string" ? { alertName: value.alert_name } : {}),
	  ...(typeof value.cancelled_at === "string" ? { cancelledAt: value.cancelled_at } : {}),
	  ...(typeof value.sync_error_code === "string" ? { syncErrorCode: value.sync_error_code } : {}),
	};
}

function numberProperties<T extends Record<string, string>>(value: Record<string, unknown>, mapping: T): Partial<Record<keyof T, number>> {
  const result: Partial<Record<keyof T, number>> = {};
  for (const [target, source] of Object.entries(mapping)) if (typeof value[source] === "number") result[target as keyof T] = value[source] as number;
  return result;
}

function numericFields(value: Record<string, unknown>, keys: string[]): void {
  for (const key of keys) if (Object.hasOwn(value, key) && (typeof value[key] !== "number" || !Number.isFinite(value[key]) || (value[key] as number) < 0)) invalidResponse();
}

function plainText(value: unknown, minimum: number, maximum: number): value is string {
  return typeof value === "string" && value.trim() === value && Array.from(value).length >= minimum && Array.from(value).length <= maximum && !/[<>\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/u.test(value);
}

function boundedArray(value: unknown, maximum: number): value is unknown[] { return Array.isArray(value) && value.length <= maximum; }
function positiveInteger(value: unknown): value is number { return Number.isSafeInteger(value) && (value as number) > 0; }
function nonNegativeInteger(value: unknown): value is number { return Number.isSafeInteger(value) && (value as number) >= 0; }
function validDate(value: unknown): value is string { return typeof value === "string" && isoDate.test(value) && Number.isFinite(Date.parse(value)); }
function isRecord(value: unknown): value is Record<string, unknown> { return typeof value === "object" && value !== null && !Array.isArray(value); }
function exactKeys(value: Record<string, unknown>, expected: readonly string[]): boolean { return Object.keys(value).length === expected.length && expected.every((key) => Object.hasOwn(value, key)); }
function onlyKeys(value: Record<string, unknown>, allowed: readonly string[]): boolean { return Object.keys(value).every((key) => allowed.includes(key)); }
function hasKeys(value: Record<string, unknown>, required: readonly string[]): boolean { return required.every((key) => Object.hasOwn(value, key)); }
function invalidResponse(): never { throw new ApiFailure(502, "invalid_response"); }

export async function readAdvisory(host: PraxisMonitoringHost, signal:AbortSignal) {
  const response = await host.request({
    audience: monitoringAudience, path: basePath+"/diagnosis/ai",
    init: { method:"GET", headers:{Accept:"application/json"}, signal, cache:"no-store" },
  });
  const value=await responseJSON(response);
  if(!isRecord(value)||!isRecord(value.ai_diagnosis)) invalidResponse();
  const advice=parseAdvice(value.ai_diagnosis);
  if (!advice.summary) return {message:advice.message,primary:undefined};
  const primary=parseDiagnosisReport(value.deterministic).primaryCandidate;
  if(!primary) invalidResponse();
  return {primary,...advice};
}

export async function readAlertAdvice(host:PraxisMonitoringHost,alert:ActiveAlert,signal:AbortSignal){
  const params=new URLSearchParams({alert_fingerprint:alert.fingerprint,alert_starts_at:alert.startsAt});
  const response=await host.request({audience:monitoringAudience,path:basePath+"/diagnosis/ai?"+params.toString(),
    init:{method:"GET",headers:{Accept:"application/json"},signal,cache:"no-store"}});
  const value=await responseJSON(response);
  if(!isRecord(value)||!isRecord(value.ai_diagnosis)||!boundedArray(value.metrics,16))invalidResponse();
  const metrics:Record<string,number>={};
  for(const m of value.metrics){
    if(!isRecord(m)||typeof m.key!=="string"||!/^[a-z][a-z0-9_]{0,63}$/.test(m.key)||typeof m.value!=="number"||!Number.isFinite(m.value))invalidResponse();
    metrics[m.key]=m.value;
  }
  return {metrics,advice:parseAdvice(value.ai_diagnosis)};
}

function parseAdvice(ai:Record<string,unknown>){
  if(ai.status!=="available") return {message:ai.status==="quarantined"?"模型输出未通过校验，已隔离。":
    ai.reason==="no_actionable_diagnosis"?"当前证据不足，暂时无法生成模型建议。":ai.status==="disabled"?"尚未启用企业模型诊断。":"企业模型暂不可用。"};
  const a=ai.advisory;
  if(!isRecord(a)||a.classification!=="inference"||a.advisory_only!==true||
    !validDate(a.generated_at)||typeof a.summary!=="string"||!a.summary.trim()||a.summary.length>800||
    !boundedArray(a.evidence_codes,8)||!a.evidence_codes.length||!a.evidence_codes.every(x=>typeof x==="string"&&stableKey.test(x))||
    !boundedArray(a.suggested_steps,5)||!a.suggested_steps.every(x=>typeof x==="string"&&x.length<=320))invalidResponse();
  return {summary:a.summary, cached:a.cached===true, model:typeof a.model==="string"?a.model:"",
    generatedAt:a.generated_at as string, codes:a.evidence_codes as string[], steps:a.suggested_steps as string[]};
}

export type HistoryWindow = "24h" | "7d";
export type HistoryPoint = { time: number; healthy: number; degraded: number; unavailable: number; unknown: number };
export interface HistorySeries { start: number; end: number; step: number; points: HistoryPoint[] }

export async function readHistory(host: PraxisMonitoringHost, range: HistoryWindow, signal: AbortSignal): Promise<HistorySeries> {
  if (range !== "24h" && range !== "7d") throw new ApiFailure(400,"invalid_request");
  const response = await host.request({audience:monitoringAudience,path:basePath+"/history?window="+range,
    init:{method:"GET",headers:{Accept:"application/json"},signal}});
  const data=await responseJSON(response);
  const [step,count]=range==="24h"?[300,288]:[1800,336];
  if (!isRecord(data) || data.window!==range || data.step!==step ||
      typeof data.start!=="number" || !Number.isSafeInteger(data.start) || data.start<=0 ||
      data.end!==data.start+step*(count-1) || !Array.isArray(data.points) || data.points.length>count) invalidResponse();
  const {start,end}=data;
  let previous=0;
  const points:HistoryPoint[]=[];
  for (const p of data.points) {
    if(!isRecord(p) || typeof p.time!=="number" || p.time<=previous || p.time<start || p.time>end ||
      (p.time-start)%step!==0 || ![p.healthy,p.degraded,p.unavailable,p.unknown].every(v=>typeof v==="number" && Number.isSafeInteger(v) && v>=0)) invalidResponse();
    previous=p.time;
    points.push(p as HistoryPoint);
  }
  return {start,end,step,points};
}
