import { Activity, AlertTriangle, ArrowRight, CheckCircle2, CircleHelp, Database, ExternalLink, Gauge, MessageSquareText, RefreshCw, Server, ShieldCheck, Wrench } from "lucide-react";
import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import type { MonitoringView, PraxisMonitoringHost } from "./contracts";
import { monitoringCapabilities } from "./contracts";
import { CapacityChart } from "./components/CapacityChart";
import { CapacityTable } from "./components/CapacityTable";
import { Button, Dialog, Drawer, Input, Select, SelectOption, Textarea } from "./components/ui";
import { createI18n } from "./i18n";
import type { MessageKey } from "./locales/types";
import { ApiFailure, acknowledgeAlert, appendOperatorNote, cancelMaintenance, createMaintenance, readDiagnosisLink, readExpertLink, readIncidentTimeline, readMaintenance, readOverview, type ActiveAlert, type DiagnosisCandidate, type DiagnosisReport, type ExpertLink, type ExpertLinkKind, type IncidentTimeline, type MaintenanceWindow, type Overview, type PipelineComponent, type SLOInput } from "./project-client";
import { formatDuration, formatValue } from "./presenters";

export function MonitoringPage({ host, view }: { host: PraxisMonitoringHost; view: MonitoringView }) {
  const i18n = useMemo(() => createI18n(host.locale), [host.locale]);
  const [state, setState] = useState<{ status: "loading" | "ready" | "error"; value?: Overview; code?: string }>({ status: "loading" });
  const [selected, setSelected] = useState<DiagnosisCandidate>();
  const [selectedAlert, setSelectedAlert] = useState<ActiveAlert>();
  const [ackOpen, setAckOpen] = useState(false);
  const [maintenanceOpen, setMaintenanceOpen] = useState(false);
	const [maintenanceRevision, setMaintenanceRevision] = useState(0);
  const load = useCallback((signal?: AbortSignal) => {
    setState((current) => ({ status: current.value ? "ready" : "loading", value: current.value }));
    return readOverview(host, signal).then((value) => setState({ status: "ready", value })).catch((error: unknown) => {
      if (signal?.aborted) return;
      setState({ status: "error", code: error instanceof ApiFailure ? error.code : "unavailable" });
    });
  }, [host]);
  useEffect(() => { const controller = new AbortController(); void load(controller.signal); return () => controller.abort(); }, [load]);

  if (state.status === "loading") return <ModuleState icon={<Activity />} text={i18n.t("loading")} />;
  if (state.status === "error" || !state.value) return <ModuleState error icon={<AlertTriangle />} text={state.code === "invalid_response" ? i18n.t("invalidResponse") : i18n.t("unavailable")} action={<Button variant="outline" onClick={() => void load()}>{i18n.t("retry")}</Button>} />;
  const overview = state.value;
  const conclusion = overview.status === "critical" ? i18n.t("criticalConclusion") : overview.status === "degraded" ? (overview.diagnosis.status === "incomplete" || overview.unknownOwnerCount > 0 ? i18n.t("unknownConclusion") : i18n.t("degradedConclusion")) : i18n.t("systemConverged");
  return <main className="pm-page">
    <header className="pm-page-header"><div><p className="pm-eyebrow">{i18n.t("eyebrow")}</p><h1>{pageTitle(view, i18n.t)}</h1><p>{i18n.t("subtitle")}</p></div><div className="pm-header-actions"><span>{i18n.t("observed")} <time dateTime={overview.generatedAt}>{i18n.date(overview.generatedAt)}</time></span><Button variant="outline" onClick={() => void load()}><RefreshCw />{i18n.t("refresh")}</Button>{host.hasCapability(monitoringCapabilities.maintenance) && <Button onClick={() => setMaintenanceOpen(true)}><Wrench />{i18n.t("createMaintenance")}</Button>}</div></header>
    {view === "overview" && <OverviewSurface overview={overview} conclusion={conclusion} i18n={i18n} onSelect={setSelected} />}
    {view === "capacity" && <EvidenceSection title={i18n.t("capacityHorizon")} description={i18n.t("capacityDescription")}><CapacityChart values={overview.capacities} /><CapacityTable values={overview.capacities} i18n={i18n} /></EvidenceSection>}
    {view === "queues" && <QueueSurface overview={overview} i18n={i18n} />}
    {view === "dependencies" && <DependencySurface overview={overview} i18n={i18n} />}
    {view === "slo" && <SLOSurface values={overview.sloInputs} i18n={i18n} />}
    {view === "alerts" && <AlertSurface overview={overview} i18n={i18n} onSelect={setSelectedAlert} />}
    {view === "diagnosis" && <DiagnosisSurface report={overview.diagnosis} i18n={i18n} onSelect={setSelected} />}
    {view === "services" && <ServiceSurface overview={overview} i18n={i18n} />}
    {view === "traces" && <TraceEntrySurface host={host} overview={overview} />}
	    {view === "controls" && <ControlsSurface host={host} revision={maintenanceRevision} />}
	    {view === "pipeline" && <PipelineSurface overview={overview} i18n={i18n} />}
    <Drawer open={selected !== undefined && !ackOpen} onOpenChange={(open) => { if (!open) setSelected(undefined); }} title={i18n.t("details")}>
      {selected && <DiagnosisDrawer host={host} diagnosis={selected} i18n={i18n} />}
    </Drawer>
    <Drawer open={selectedAlert !== undefined && !ackOpen} onOpenChange={(open) => { if (!open) setSelectedAlert(undefined); }} title={i18n.t("alertDetails")}>
      {selectedAlert && <AlertDrawer host={host} alert={selectedAlert} i18n={i18n} onAcknowledge={() => setAckOpen(true)} />}
    </Drawer>
    <AcknowledgeDialog host={host} alert={selectedAlert} open={ackOpen} onOpenChange={setAckOpen} onComplete={() => { setAckOpen(false); setSelectedAlert(undefined); void load(); }} />
	    <MaintenanceDialog host={host} overview={overview} open={maintenanceOpen} onOpenChange={setMaintenanceOpen} onComplete={() => { setMaintenanceOpen(false); setMaintenanceRevision((value) => value + 1); void load(); }} />
  </main>;
}

function OverviewSurface({ overview, conclusion, i18n, onSelect }: { overview: Overview; conclusion: string; i18n: ReturnType<typeof createI18n>; onSelect(value: DiagnosisCandidate): void }) {
  const primaryImpact = overview.diagnosis.primaryCandidate ? diagnosisCopy(overview.diagnosis.primaryCandidate, i18n).impact : i18n.t("incidentEmpty");
  return <div className="pm-overview-grid">
    <section className={`pm-conclusion pm-conclusion-${overview.status}`}><div className="pm-conclusion-copy"><span className="pm-conclusion-icon">{overview.status === "healthy" ? <CheckCircle2 /> : <AlertTriangle />}</span><div><p>{overview.status}</p><h2>{conclusion}</h2><span>{primaryImpact}</span></div></div><div className="pm-facts"><Fact label={i18n.t("activeFindings")} value={overview.diagnosis.candidates.length + overview.alerts.items.length} /><Fact label={i18n.t("healthyOwners")} value={overview.healthyOwnerCount} /><Fact label={i18n.t("unknownSignals")} value={overview.unknownOwnerCount} /><Fact label={i18n.t("targets")} value={overview.targetCount} /></div></section>
    <section className="pm-incident-rail"><SectionHeader icon={<AlertTriangle />} title={i18n.t("incidentRail")} />{overview.diagnosis.candidates.length === 0 ? <Empty text={i18n.t("incidentEmpty")} /> : overview.diagnosis.candidates.slice(0, 4).map((value) => <Button unstyled className="pm-finding" key={value.candidateId} onClick={() => onSelect(value)}><Status severity={value.severity} value={value.severity} /><strong>{diagnosisCopy(value, i18n).cause}</strong><small>{value.owner} · {value.confidence}{value.exclusions.length > 0 ? ` · ${i18n.t("excluded")}` : ""}</small><ArrowRight /></Button>)}</section>
    <section className="pm-capacity-region"><SectionHeader icon={<Gauge />} title={i18n.t("capacityHorizon")} description={i18n.t("capacityDescription")} /><CapacityChart values={overview.capacities} /><CapacityTable values={overview.capacities.slice(0, 6)} i18n={i18n} /></section>
    <section className="pm-dependency-region"><SectionHeader icon={<Server />} title={i18n.t("dependencies")} />{overview.dependencies.length === 0 ? <Empty text={i18n.t("dependenciesEmpty")} /> : <ul className="pm-signal-list">{overview.dependencies.slice(0, 8).map((value) => <li key={`${value.owner}:${value.key}`}><span><strong>{value.key}</strong><small>{value.owner} · {value.kind}</small></span><Status severity={dependencySeverity(value.state)} value={value.state} /></li>)}</ul>}</section>
  </div>;
}

function QueueSurface({ overview, i18n }: { overview: Overview; i18n: ReturnType<typeof createI18n> }) {
  return <EvidenceSection title={i18n.t("queues")} description={i18n.t("queuesEmpty")}><div className="pm-table-wrap"><table className="pm-table"><thead><tr><th>{i18n.t("owner")}</th><th>{i18n.t("signal")}</th><th>{i18n.t("state")}</th><th>{i18n.t("depth")}</th><th>{i18n.t("oldest")}</th><th>{i18n.t("drain")}</th></tr></thead><tbody>{overview.queues.map((value) => <tr key={`${value.owner}:${value.key}`}><td><strong>{value.owner}</strong></td><td><code>{value.key}</code></td><td><Status severity={queueSeverity(value.state)} value={value.state} /></td><td>{formatValue(value.depth, value.meta.unit, i18n)}</td><td>{formatDuration(value.oldestAgeSeconds, i18n)}</td><td>{formatDuration(value.drainETASeconds, i18n)}</td></tr>)}</tbody></table></div>{overview.queues.length === 0 && <Empty text={i18n.t("queuesEmpty")} />}</EvidenceSection>;
}

function DependencySurface({ overview, i18n }: { overview: Overview; i18n: ReturnType<typeof createI18n> }) {
  return <EvidenceSection title={i18n.t("dependencies")} description={i18n.t("dependenciesEmpty")}><ul className="pm-detail-list">{overview.dependencies.map((value) => <li key={`${value.owner}:${value.key}`}><div><strong>{value.key}</strong><span>{value.owner} · {value.kind}{value.required ? " · required" : ""}</span></div><Status severity={dependencySeverity(value.state)} value={value.state} /></li>)}</ul>{overview.dependencies.length === 0 && <Empty text={i18n.t("dependenciesEmpty")} />}</EvidenceSection>;
}

function SLOSurface({ values, i18n }: { values: SLOInput[]; i18n: ReturnType<typeof createI18n> }) {
  return <EvidenceSection title={i18n.t("slo")} description={i18n.t("sloDescription")}><div className="pm-table-wrap"><table className="pm-table"><thead><tr><th>{i18n.t("owner")}</th><th>{i18n.t("signal")}</th><th>{i18n.t("state")}</th><th>{i18n.t("objective")}</th><th>{i18n.t("successRatio")}</th><th>{i18n.t("badEvents")}</th><th>{i18n.t("budgetBurn")}</th></tr></thead><tbody>{values.map((value) => { const success = sloSuccess(value); const burn = sloBurn(value); const failing = success !== undefined && value.objective !== undefined && success < value.objective; return <tr key={`${value.owner}:${value.key}`}><td><strong>{value.owner}</strong></td><td><code>{value.key}</code></td><td><Status severity={!value.meta.known ? "unknown" : failing ? "critical" : "info"} value={!value.meta.known ? value.meta.availability : failing ? "below_objective" : "within_objective"} /></td><td>{formatRatio(value.objective, i18n)}</td><td>{formatRatio(success, i18n)}</td><td>{formatValue(value.bad, value.meta.unit, i18n)}</td><td>{burn === undefined ? "—" : `${i18n.number(burn, 2)}×`}</td></tr>; })}</tbody></table></div>{values.length === 0 && <Empty text={i18n.t("sloEmpty")} />}</EvidenceSection>;
}

function sloSuccess(value: SLOInput): number | undefined { return value.total !== undefined && value.good !== undefined && value.total > 0 ? value.good / value.total : undefined; }
function sloBurn(value: SLOInput): number | undefined { const allowed = value.objective === undefined ? undefined : 1 - value.objective; return allowed !== undefined && allowed > 0 && value.total !== undefined && value.bad !== undefined && value.total > 0 ? (value.bad / value.total) / allowed : undefined; }
function formatRatio(value: number | undefined, i18n: ReturnType<typeof createI18n>): string { return value === undefined ? "—" : `${i18n.number(value * 100, 3)}%`; }

function DiagnosisSurface({ report, i18n, onSelect }: { report: DiagnosisReport; i18n: ReturnType<typeof createI18n>; onSelect(value: DiagnosisCandidate): void }) {
  return <EvidenceSection title={i18n.t("diagnosis")} description={i18n.t("diagnosisDescription")}><div className="pm-diagnosis-summary"><span>{i18n.t("diagnosisStatus")}</span><Status severity={report.status === "critical" ? "critical" : report.status === "degraded" ? "warning" : report.status === "incomplete" ? "unknown" : "info"} value={report.status} />{report.primaryCandidate && <Button unstyled onClick={() => onSelect(report.primaryCandidate!)}><strong>{i18n.t("primaryCandidate")}</strong><span>{diagnosisCopy(report.primaryCandidate, i18n).cause}</span><code>{report.primaryCandidate.component}</code></Button>}</div><div className="pm-diagnosis-list">{report.candidates.map((value) => { const copy = diagnosisCopy(value, i18n); return <Button unstyled key={value.candidateId} onClick={() => onSelect(value)}><Status severity={value.severity} value={value.severity} /><span><strong>{copy.cause}</strong><small>{copy.impact} · {i18n.t("confidence")}: {confidenceLabel(value.confidence, i18n)}{value.exclusions.length > 0 ? ` · ${i18n.t("excluded")}` : ""}</small></span><code>{value.owner}</code><ArrowRight /></Button>; })}</div>{report.candidates.length === 0 && <Empty text={i18n.t("incidentEmpty")} />}</EvidenceSection>;
}

function DiagnosisDrawer({ host, diagnosis, i18n }: { host: PraxisMonitoringHost; diagnosis: DiagnosisCandidate; i18n: ReturnType<typeof createI18n> }) {
  const copy = diagnosisCopy(diagnosis, i18n);
  return <div className="pm-drawer-body"><Status severity={diagnosis.severity} value={diagnosis.severity} /><h2>{copy.cause}</h2><p>{copy.impact}</p><dl><div><dt>{i18n.t("owner")}</dt><dd>{diagnosis.owner}</dd></div><div><dt>{i18n.t("signal")}</dt><dd><code>{diagnosis.component}</code></dd></div><div><dt>{i18n.t("confidence")}</dt><dd>{confidenceLabel(diagnosis.confidence, i18n)}</dd></div><div><dt>{i18n.t("directEvidence")}</dt><dd>{diagnosis.directEvidence.map((value) => `${value.kind}:${value.key} · ${value.state}`).join("; ")}</dd></div><div><dt>{i18n.t("correlativeEvidence")}</dt><dd>{diagnosis.correlativeEvidence.length > 0 ? diagnosis.correlativeEvidence.map((value) => `${value.alertName} · ${value.alertFingerprint}`).join("; ") : i18n.t("none")}</dd></div><div><dt>{i18n.t("observed")}</dt><dd>{i18n.date(diagnosis.observedAt)}</dd></div></dl>{diagnosis.exclusions.length > 0 && <section className="pm-exclusions"><h3>{i18n.t("exclusions")}</h3><ul>{diagnosis.exclusions.map((value) => <li key={`${value.code}:${value.relatedCandidateId ?? "none"}`}>{exclusionLabel(value.code, i18n)}{value.relatedCandidateId ? ` · ${value.relatedCandidateId}` : ""}</li>)}</ul></section>}{diagnosis.directEvidence.some((item) => item.values.length > 0) && <ul className="pm-evidence-values">{diagnosis.directEvidence.flatMap((item) => item.values.map((value) => <li key={`${item.kind}:${item.key}:${value.key}`}><code>{value.key}</code><span>{i18n.number(value.value)} {value.unit}</span></li>))}</ul>}<section className="pm-next-steps"><h3>{i18n.t("nextSteps")}</h3><ol><li><strong>{i18n.t("immediateAction")}</strong> {copy.immediateAction}</li><li><strong>{i18n.t("longTermAction")}</strong> {copy.longTermAction}</li></ol></section><DiagnosisEvidenceLinks host={host} diagnosis={diagnosis} i18n={i18n} /></div>;
}

function DiagnosisEvidenceLinks({ host, diagnosis, i18n }: { host: PraxisMonitoringHost; diagnosis: DiagnosisCandidate; i18n: ReturnType<typeof createI18n> }) {
  const [state, setState] = useState<{ status: "idle" | "loading" | "ready" | "error"; kind?: ExpertLinkKind; link?: ExpertLink }>({ status: "idle" });
  const allowed = host.hasCapability(monitoringCapabilities.expertLink);
  async function generate(kind: ExpertLinkKind) {
    setState({ status: "loading", kind });
    try {
      const link = await readDiagnosisLink(host, diagnosis.candidateId, kind);
      setState({ status: "ready", kind, link });
    } catch {
      setState({ status: "error", kind });
    }
  }
  return <section className="pm-diagnosis-links"><h3>{i18n.t("serverOwnedQuery")}</h3><p>{i18n.t("diagnosisQueryHelp")}</p><div>{diagnosis.traceQuery && <Button variant="outline" disabled={!allowed || state.status === "loading"} onClick={() => void generate("trace")}>{state.status === "loading" && state.kind === "trace" ? i18n.t("generatingLink") : i18n.t("traceView")}</Button>}{diagnosis.logQuery && <Button variant="outline" disabled={!allowed || state.status === "loading"} onClick={() => void generate("logs")}>{state.status === "loading" && state.kind === "logs" ? i18n.t("generatingLink") : i18n.t("logView")}</Button>}{state.link && <a className="pm-button pm-button-outline" href={state.link.url} target="_blank" rel="noopener noreferrer">{i18n.t("openGrafana")}<ExternalLink /></a>}</div>{!allowed && <p className="pm-form-error">{i18n.t("noAccess")}</p>}{state.status === "error" && <p className="pm-form-error">{i18n.t("unavailable")}</p>}</section>;
}

function AlertSurface({ overview, i18n, onSelect }: { overview: Overview; i18n: ReturnType<typeof createI18n>; onSelect(value: ActiveAlert): void }) {
  if (overview.alerts.availability === "not_configured") return <EvidenceSection title={i18n.t("alerts")} description={i18n.t("alertsDescription")}><ModuleState error icon={<CircleHelp />} text={i18n.t("alertFeedNotConfigured")} /></EvidenceSection>;
  if (overview.alerts.availability === "unavailable") return <EvidenceSection title={i18n.t("alerts")} description={i18n.t("alertsDescription")}><ModuleState error icon={<AlertTriangle />} text={i18n.t("alertFeedUnavailable")} /></EvidenceSection>;
  return <EvidenceSection title={i18n.t("alerts")} description={i18n.t("alertsDescription")}><div className="pm-diagnosis-list">{overview.alerts.items.map((value) => <Button unstyled key={value.fingerprint} onClick={() => onSelect(value)}><Status severity={value.severity} value={value.severity} /><span><strong>{value.alertName}</strong><small>{alertImpact(value, i18n)}</small></span><code>{value.owner}</code><ArrowRight /></Button>)}</div>{overview.alerts.items.length === 0 && <Empty text={i18n.t("alertFeedEmpty")} />}</EvidenceSection>;
}

function AlertDrawer({ host, alert, i18n, onAcknowledge }: { host: PraxisMonitoringHost; alert: ActiveAlert; i18n: ReturnType<typeof createI18n>; onAcknowledge(): void }) {
  const [timeline, setTimeline] = useState<{ status: "loading" | "ready" | "error"; value?: IncidentTimeline }>({ status: "loading" });
  const [noteOpen, setNoteOpen] = useState(false);
  const [noteBody, setNoteBody] = useState("");
  const [noteFailure, setNoteFailure] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const loadTimeline = useCallback((signal?: AbortSignal) => readIncidentTimeline(host, alert, signal)
    .then((value) => setTimeline({ status: "ready", value }))
    .catch(() => { if (!signal?.aborted) setTimeline({ status: "error" }); }), [host, alert]);
  useEffect(() => { const controller = new AbortController(); void loadTimeline(controller.signal); return () => controller.abort(); }, [loadTimeline]);
  const entries = timeline.value ? [
    ...(timeline.value.acknowledgement ? [{ key: timeline.value.acknowledgement.acknowledgementID, kind: "acknowledgement" as const, body: timeline.value.acknowledgement.reason, actor: timeline.value.acknowledgement.acknowledgedBy, at: timeline.value.acknowledgement.acknowledgedAt }] : []),
    ...timeline.value.notes.map((note) => ({ key: note.noteID, kind: "note" as const, body: note.body, actor: note.createdBy, at: note.createdAt })),
  ].sort((left, right) => Date.parse(right.at) - Date.parse(left.at)) : [];
  async function submitNote() {
    setSubmitting(true); setNoteFailure("");
    try { await appendOperatorNote(host, alert, noteBody); setNoteBody(""); setNoteOpen(false); await loadTimeline(); }
    catch (error) { setNoteFailure(error instanceof ApiFailure && error.status === 409 ? i18n.t("conflict") : i18n.t("unavailable")); }
    finally { setSubmitting(false); }
  }
  return <div className="pm-drawer-body"><Status severity={alert.severity} value={alert.severity} /><h2>{alert.alertName}</h2><p>{alertImpact(alert, i18n)}</p><dl><div><dt>{i18n.t("owner")}</dt><dd>{alert.owner}</dd></div>{alert.service && <div><dt>{i18n.t("serviceName")}</dt><dd><code>{alert.service}</code></dd></div>}<div><dt>{i18n.t("state")}</dt><dd>{alert.state}</dd></div><div><dt>{i18n.t("startedAt")}</dt><dd>{i18n.date(alert.startsAt)}</dd></div><div><dt>{i18n.t("updatedAt")}</dt><dd>{i18n.date(alert.updatedAt)}</dd></div><div><dt>{i18n.t("fingerprint")}</dt><dd><code>{alert.fingerprint}</code></dd></div></dl><div className="pm-drawer-actions">{host.hasCapability(monitoringCapabilities.acknowledge) && <Button onClick={onAcknowledge}>{i18n.t("acknowledge")}<ArrowRight /></Button>}{host.hasCapability(monitoringCapabilities.note) && <Button variant="outline" onClick={() => setNoteOpen(true)}><MessageSquareText />{i18n.t("addNote")}</Button>}</div><section className="pm-timeline"><div className="pm-timeline-header"><h3>{i18n.t("operatorTimeline")}</h3>{timeline.status === "error" && <Button variant="ghost" onClick={() => void loadTimeline()}>{i18n.t("retry")}</Button>}</div>{timeline.status === "loading" && <p>{i18n.t("loading")}</p>}{timeline.status === "error" && <p className="pm-form-error">{i18n.t("unavailable")}</p>}{timeline.status === "ready" && entries.length === 0 && <p>{i18n.t("timelineEmpty")}</p>}{entries.map((entry) => <article key={entry.key}><span><MessageSquareText /></span><div><strong>{entry.kind === "acknowledgement" ? i18n.t("acknowledged") : i18n.t("operatorNote")}</strong><p>{entry.body}</p><small>{entry.actor} · {i18n.date(entry.at)}</small></div></article>)}</section><Dialog open={noteOpen} onOpenChange={(open) => { if (!submitting) setNoteOpen(open); }} title={i18n.t("noteTitle")} description={i18n.t("noteHelp")}><div className="pm-form"><label>{i18n.t("noteBody")}<Textarea value={noteBody} maxLength={2000} rows={7} onChange={(event) => setNoteBody(event.target.value)} /></label><p className="pm-form-hint">{i18n.t("credentialWarning")}</p>{noteFailure && <p className="pm-form-error" role="alert">{noteFailure}</p>}<div className="pm-dialog-actions"><Button variant="ghost" disabled={submitting} onClick={() => setNoteOpen(false)}>{i18n.t("cancel")}</Button><Button disabled={submitting || noteBody.trim().length === 0} onClick={() => void submitNote()}>{submitting ? i18n.t("submitting") : i18n.t("submit")}</Button></div></div></Dialog></div>;
}

function ServiceSurface({ overview, i18n }: { overview: Overview; i18n: ReturnType<typeof createI18n> }) {
  const owners = [...new Set([...overview.capacities.map((value) => value.owner), ...overview.queues.map((value) => value.owner), ...overview.dependencies.map((value) => value.owner), ...overview.diagnosis.candidates.map((value) => value.owner)])].sort();
  return <EvidenceSection title={i18n.t("services")} description={i18n.t("capacityDescription")}><div className="pm-owner-grid">{owners.map((owner) => { const findings = overview.diagnosis.candidates.filter((value) => value.owner === owner); const strongest = findings.find((value) => value.exclusions.length === 0) ?? findings[0]; return <article key={owner}><Server /><div><strong>{owner}</strong><span>{overview.capacities.filter((value) => value.owner === owner).length} capacity · {overview.queues.filter((value) => value.owner === owner).length} queue</span></div><Status severity={strongest?.severity ?? "info"} value={strongest?.severity ?? "healthy"} /></article>; })}</div></EvidenceSection>;
}

function PipelineSurface({ overview, i18n }: { overview: Overview; i18n: ReturnType<typeof createI18n> }) {
	if (overview.pipeline.availability === "not_configured") return <EvidenceSection title={i18n.t("pipeline")} description={i18n.t("pipelineHelp")}><ModuleState error icon={<CircleHelp />} text={i18n.t("pipelineNotConfigured")} /></EvidenceSection>;
	if (overview.pipeline.availability === "unavailable") return <EvidenceSection title={i18n.t("pipeline")} description={i18n.t("pipelineHelp")}><ModuleState error icon={<AlertTriangle />} text={i18n.t("pipelineUnavailable")} /></EvidenceSection>;
	const components = Object.fromEntries(overview.pipeline.components.map((value) => [value.key, value])) as Record<PipelineComponent["key"], PipelineComponent>;
	return <EvidenceSection title={i18n.t("pipeline")} description={i18n.t("pipelineHelp")}><div className="pm-pipeline-stages">
		<PipelineStage title={i18n.t("pipelineCollection")} items={[components.prometheus, components.collector]} i18n={i18n} />
		<ArrowRight className="pm-pipeline-arrow" />
		<PipelineStage title={i18n.t("pipelineProcessing")} items={[components.alertmanager, components.tempo, components.loki]} i18n={i18n} />
		<ArrowRight className="pm-pipeline-arrow" />
		<PipelineStage title={i18n.t("pipelineExploration")} items={[components.grafana]} i18n={i18n} />
	</div><p className="pm-pipeline-note">{i18n.t("pipelineIsolation")}</p></EvidenceSection>;
}

function PipelineStage({ title, items, i18n }: { title: string; items: PipelineComponent[]; i18n: ReturnType<typeof createI18n> }) {
	return <section className="pm-pipeline-stage"><h3>{title}</h3><div>{items.map((value) => <article key={value.key}><span className="pm-pipeline-component-icon"><Database /></span><div><strong>{pipelineComponentName(value.key, i18n)}</strong><small>{pipelineComponentRole(value.key, i18n)}</small>{value.observedAt && <time dateTime={value.observedAt}>{i18n.date(value.observedAt)}</time>}</div><Status severity={value.state === "healthy" ? "info" : value.state === "unavailable" ? "critical" : "unknown"} value={pipelineState(value.state, i18n)} /></article>)}</div></section>;
}

function pipelineComponentName(value: PipelineComponent["key"], i18n: ReturnType<typeof createI18n>): string {
	const keys: Record<PipelineComponent["key"], MessageKey> = { prometheus: "componentPrometheus", alertmanager: "componentAlertmanager", collector: "componentCollector", tempo: "componentTempo", loki: "componentLoki", grafana: "componentGrafana" };
	return i18n.t(keys[value]);
}

function pipelineComponentRole(value: PipelineComponent["key"], i18n: ReturnType<typeof createI18n>): string {
	const keys: Record<PipelineComponent["key"], MessageKey> = { prometheus: "rolePrometheus", alertmanager: "roleAlertmanager", collector: "roleCollector", tempo: "roleTempo", loki: "roleLoki", grafana: "roleGrafana" };
	return i18n.t(keys[value]);
}

function pipelineState(value: PipelineComponent["state"], i18n: ReturnType<typeof createI18n>): string {
	const keys: Record<PipelineComponent["state"], MessageKey> = { healthy: "pipelineHealthy", unavailable: "pipelineDown", unknown: "unknown" };
	return i18n.t(keys[value]);
}

function ControlsSurface({ host, revision }: { host: PraxisMonitoringHost; revision: number }) {
	const i18n = createI18n(host.locale);
	const [state, setState] = useState<{ status: "loading" | "ready" | "error"; items: MaintenanceWindow[] }>({ status: "loading", items: [] });
	const [selected, setSelected] = useState<MaintenanceWindow>();
	const [submitting, setSubmitting] = useState(false);
	const [failure, setFailure] = useState("");
	const load = useCallback((signal?: AbortSignal) => {
		setState((current) => ({ status: current.items.length > 0 ? "ready" : "loading", items: current.items }));
		return readMaintenance(host, signal).then((items) => setState({ status: "ready", items })).catch(() => {
			if (!signal?.aborted) setState({ status: "error", items: [] });
		});
	}, [host]);
	useEffect(() => { const controller = new AbortController(); void load(controller.signal); return () => controller.abort(); }, [load, revision]);
	async function confirmCancel() {
		if (!selected) return;
		setSubmitting(true); setFailure("");
		try { await cancelMaintenance(host, selected); setSelected(undefined); await load(); }
		catch (error) { setFailure(error instanceof ApiFailure && error.status === 409 ? i18n.t("conflict") : i18n.t("unavailable")); }
		finally { setSubmitting(false); }
	}
	return <EvidenceSection title={i18n.t("controls")} description={i18n.t("controlsHelp")}>
		{state.status === "loading" && <ModuleState icon={<Activity />} text={i18n.t("loading")} />}
		{state.status === "error" && <ModuleState error icon={<AlertTriangle />} text={i18n.t("unavailable")} action={<Button variant="outline" onClick={() => void load()}>{i18n.t("retry")}</Button>} />}
		{state.status === "ready" && <div className="pm-table-wrap"><table className="pm-table"><thead><tr><th>{i18n.t("owner")}</th><th>{i18n.t("maintenanceScope")}</th><th>{i18n.t("state")}</th><th>{i18n.t("silenceState")}</th><th>{i18n.t("startsAt")}</th><th>{i18n.t("endsAt")}</th><th>{i18n.t("actions")}</th></tr></thead><tbody>{state.items.map((value) => <tr key={value.windowID}><td><strong>{value.owner}</strong></td><td><code>{[value.serviceName, value.alertName].filter(Boolean).join(" · ") || i18n.t("ownerWide")}</code></td><td><Status severity={value.status === "active" ? "warning" : value.status === "cancelled" || value.status === "ended" ? "info" : "unknown"} value={maintenanceState(value.status, i18n)} /></td><td><span>{silenceState(value.silenceState, i18n)}</span><small>{i18n.t("syncAttempts")} {i18n.number(value.syncAttempt, 0)}</small></td><td>{i18n.date(value.startsAt)}</td><td>{i18n.date(value.endsAt)}</td><td>{(value.status === "active" || value.status === "scheduled") && <Button variant="ghost" onClick={() => { setFailure(""); setSelected(value); }}>{i18n.t("cancelMaintenance")}</Button>}</td></tr>)}</tbody></table></div>}
		{state.status === "ready" && state.items.length === 0 && <Empty text={i18n.t("maintenanceEmpty")} />}
		<Dialog open={selected !== undefined} onOpenChange={(open) => { if (!open && !submitting) setSelected(undefined); }} title={i18n.t("cancelMaintenanceTitle")} description={i18n.t("cancelMaintenanceHelp")}><div className="pm-form">{selected && <p><strong>{selected.owner}</strong> · {i18n.date(selected.startsAt)} — {i18n.date(selected.endsAt)}</p>}{failure && <p className="pm-form-error" role="alert">{failure}</p>}<div className="pm-dialog-actions"><Button variant="ghost" disabled={submitting} onClick={() => setSelected(undefined)}>{i18n.t("close")}</Button><Button disabled={submitting} onClick={() => void confirmCancel()}>{submitting ? i18n.t("submitting") : i18n.t("cancelMaintenance")}</Button></div></div></Dialog>
	</EvidenceSection>;
}

function maintenanceState(value: MaintenanceWindow["status"], i18n: ReturnType<typeof createI18n>): string {
	const keys: Record<MaintenanceWindow["status"], MessageKey> = { scheduled: "maintenanceScheduled", active: "maintenanceActive", ended: "maintenanceEnded", cancelled: "maintenanceCancelled" };
	return i18n.t(keys[value]);
}

function silenceState(value: MaintenanceWindow["silenceState"], i18n: ReturnType<typeof createI18n>): string {
	const keys: Record<MaintenanceWindow["silenceState"], MessageKey> = { pending: "silencePending", delivering: "silenceDelivering", retry: "silenceRetry", applied: "silenceApplied" };
	return i18n.t(keys[value]);
}

function TraceEntrySurface({ host, overview }: { host: PraxisMonitoringHost; overview: Overview }) {
  const i18n = createI18n(host.locale);
  const services = [...new Set([
    ...overview.diagnosis.candidates.map((value) => value.module),
    ...overview.capacities.map((value) => value.owner),
    ...overview.queues.map((value) => value.owner),
    ...overview.dependencies.map((value) => value.owner),
    "praxis-monitoring",
  ])].sort();
  const now = new Date();
  const [kind, setKind] = useState<ExpertLinkKind>("trace");
  const [traceID, setTraceID] = useState("");
  const [service, setService] = useState(services[0] ?? "praxis-monitoring");
  const [startsAt, setStartsAt] = useState(localDateTime(new Date(now.getTime() - 60 * 60 * 1000)));
  const [endsAt, setEndsAt] = useState(localDateTime(now));
  const [state, setState] = useState<{ status: "idle" | "loading" | "ready" | "error"; link?: ExpertLink; code?: string }>({ status: "idle" });
  const allowed = host.hasCapability(monitoringCapabilities.expertLink);
  async function generate() {
    setState({ status: "loading" });
    try {
      const link = await readExpertLink(host, { kind, traceID, service, startsAt: new Date(startsAt), endsAt: new Date(endsAt) });
      setState({ status: "ready", link });
    } catch (error) {
      setState({ status: "error", code: error instanceof ApiFailure ? error.code : "unavailable" });
    }
  }
  return <section className="pm-expert-entry">
    <div className="pm-expert-context"><SectionHeader icon={<Activity />} title={i18n.t("traces")} description={i18n.t("tracesHelp")} /><div className="pm-expert-contract"><ShieldCheck /><div><strong>{i18n.t("serverOwnedQuery")}</strong><p>{i18n.t("serverOwnedQueryHelp")}</p></div></div></div>
    <form className="pm-expert-form" onSubmit={(event) => { event.preventDefault(); void generate(); }}>
      <label>{i18n.t("evidenceKind")}<Select value={kind} onChange={(event) => setKind(event.target.value as ExpertLinkKind)}><SelectOption value="trace">{i18n.t("traceView")}</SelectOption><SelectOption value="logs">{i18n.t("logView")}</SelectOption></Select></label>
      <label>{i18n.t("serviceName")}<Select value={service} onChange={(event) => setService(event.target.value)}>{services.map((value) => <SelectOption key={value} value={value}>{value}</SelectOption>)}</Select></label>
      <label className="pm-form-wide">{i18n.t("traceID")}<Input value={traceID} maxLength={32} autoComplete="off" spellCheck={false} placeholder="0123456789abcdef0123456789abcdef" onChange={(event) => { setTraceID(event.target.value.toLowerCase().trim()); setState({ status: "idle" }); }} /></label>
      <label>{i18n.t("startsAt")}<Input type="datetime-local" value={startsAt} onChange={(event) => setStartsAt(event.target.value)} /></label>
      <label>{i18n.t("endsAt")}<Input type="datetime-local" value={endsAt} onChange={(event) => setEndsAt(event.target.value)} /></label>
      {!allowed && <p className="pm-form-error pm-form-wide">{i18n.t("noAccess")}</p>}
      {state.status === "error" && <p className="pm-form-error pm-form-wide">{state.code === "not_configured" ? i18n.t("notConfigured") : i18n.t("unavailable")}</p>}
      <div className="pm-expert-actions pm-form-wide"><Button type="submit" disabled={!allowed || state.status === "loading" || traceID.length !== 32 || !startsAt || !endsAt}>{state.status === "loading" ? i18n.t("generatingLink") : i18n.t("generateLink")}</Button>{state.link && <a className="pm-button pm-button-outline pm-expert-link" href={state.link.url} target="_blank" rel="noopener noreferrer">{i18n.t("openGrafana")}<ExternalLink /></a>}</div>
    </form>
  </section>;
}

function localDateTime(value: Date): string {
  const offset = value.getTimezoneOffset() * 60_000;
  return new Date(value.getTime() - offset).toISOString().slice(0, 16);
}

function AcknowledgeDialog({ host, alert, open, onOpenChange, onComplete }: { host: PraxisMonitoringHost; alert?: ActiveAlert; open: boolean; onOpenChange(value: boolean): void; onComplete(): void }) {
  const i18n = createI18n(host.locale); const [reason, setReason] = useState(""); const [failure, setFailure] = useState(""); const [submitting, setSubmitting] = useState(false);
  async function submit() { if (!alert) return; setSubmitting(true); setFailure(""); try { await acknowledgeAlert(host, alert, reason); setReason(""); onComplete(); } catch (error) { setFailure(error instanceof ApiFailure && error.status === 409 ? i18n.t("conflict") : i18n.t("unavailable")); } finally { setSubmitting(false); } }
  return <Dialog open={open} onOpenChange={onOpenChange} title={i18n.t("acknowledgeTitle")} description={i18n.t("acknowledgeHelp")}><div className="pm-form"><label>{i18n.t("reason")}<Textarea value={reason} maxLength={512} rows={5} onChange={(event) => setReason(event.target.value)} /></label>{failure && <p className="pm-form-error" role="alert">{failure}</p>}<div className="pm-dialog-actions"><Button variant="ghost" onClick={() => onOpenChange(false)}>{i18n.t("cancel")}</Button><Button disabled={submitting || reason.trim().length === 0} onClick={() => void submit()}>{submitting ? i18n.t("submitting") : i18n.t("submit")}</Button></div></div></Dialog>;
}

function MaintenanceDialog({ host, overview, open, onOpenChange, onComplete }: { host: PraxisMonitoringHost; overview: Overview; open: boolean; onOpenChange(value: boolean): void; onComplete(): void }) {
  const i18n = createI18n(host.locale); const owners = [...new Set([...overview.capacities.map((value) => value.owner), ...overview.dependencies.map((value) => value.owner)])].sort();
  const [owner, setOwner] = useState(owners[0] ?? ""); const [service, setService] = useState(""); const [alert, setAlert] = useState(""); const [reason, setReason] = useState(""); const [start, setStart] = useState(""); const [end, setEnd] = useState(""); const [submitting, setSubmitting] = useState(false); const [failure, setFailure] = useState("");
  async function submit() { setSubmitting(true); setFailure(""); try { await createMaintenance(host, { owner, serviceName: service, alertName: alert, reason, startsAt: new Date(start), endsAt: new Date(end) }); onComplete(); } catch { setFailure(i18n.t("unavailable")); } finally { setSubmitting(false); } }
  return <Dialog open={open} onOpenChange={onOpenChange} title={i18n.t("maintenanceTitle")} description={i18n.t("maintenanceHelp")}><div className="pm-form pm-form-grid"><label>{i18n.t("owner")}<Select value={owner} onChange={(event) => setOwner(event.target.value)}>{owners.map((value) => <SelectOption key={value} value={value}>{value}</SelectOption>)}</Select></label><label>{i18n.t("serviceName")}<Input value={service} onChange={(event) => setService(event.target.value)} /></label><label>{i18n.t("alertName")}<Input value={alert} onChange={(event) => setAlert(event.target.value)} /></label><label>{i18n.t("startsAt")}<Input type="datetime-local" value={start} onChange={(event) => setStart(event.target.value)} /></label><label>{i18n.t("endsAt")}<Input type="datetime-local" value={end} onChange={(event) => setEnd(event.target.value)} /></label><label className="pm-form-wide">{i18n.t("reason")}<Textarea value={reason} maxLength={512} rows={4} onChange={(event) => setReason(event.target.value)} /></label>{failure && <p className="pm-form-error pm-form-wide" role="alert">{failure}</p>}<div className="pm-dialog-actions pm-form-wide"><Button variant="ghost" onClick={() => onOpenChange(false)}>{i18n.t("cancel")}</Button><Button disabled={submitting || !owner || !reason.trim() || !start || !end} onClick={() => void submit()}>{submitting ? i18n.t("submitting") : i18n.t("create")}</Button></div></div></Dialog>;
}

function EvidenceSection({ title, description, children }: { title: string; description: string; children: ReactNode }) { return <section className="pm-evidence-section"><SectionHeader icon={<Activity />} title={title} description={description} />{children}</section>; }
function SectionHeader({ icon, title, description }: { icon: ReactNode; title: string; description?: string }) { return <header className="pm-section-header"><span>{icon}</span><div><h2>{title}</h2>{description && <p>{description}</p>}</div></header>; }
function Fact({ label, value }: { label: string; value: number }) { return <div><span>{label}</span><strong>{value}</strong></div>; }
function Empty({ text }: { text: string }) { return <div className="pm-empty"><CircleHelp /><span>{text}</span></div>; }
function ModuleState({ icon, text, action, error = false }: { icon: ReactNode; text: string; action?: ReactNode; error?: boolean }) { return <div className={`pm-module-state${error ? " is-error" : ""}`}>{icon}<span>{text}</span>{action}</div>; }
function Status({ severity, value }: { severity: string; value: string }) { return <span className={`pm-status pm-status-${severity}`}>{value}</span>; }
function dependencySeverity(value: string): string { return value === "unavailable" ? "critical" : value === "degraded" ? "warning" : value === "available" ? "info" : "unknown"; }
function queueSeverity(value: string): string { return value === "not_converging" ? "critical" : value === "growing" ? "warning" : value === "unknown" ? "unknown" : "info"; }
function pageTitle(view: MonitoringView, t: (key: MessageKey) => string): string { const map: Record<MonitoringView, MessageKey> = { overview: "title", services: "services", capacity: "capacityHorizon", queues: "queues", dependencies: "dependencies", slo: "slo", alerts: "alerts", diagnosis: "diagnosis", traces: "traces", controls: "controls", pipeline: "pipeline" }; return t(map[view]); }

const diagnosisCauseKeys: Record<string, MessageKey> = {
  "diagnosis.cause.evidence_unavailable": "causeEvidenceUnavailable", "diagnosis.cause.evidence_stale": "causeEvidenceStale",
  "diagnosis.cause.collection_failed": "causeCollectionFailed", "diagnosis.cause.owner_unavailable": "causeOwnerUnavailable",
  "diagnosis.cause.owner_degraded": "causeOwnerDegraded", "diagnosis.cause.owner_unknown": "causeOwnerUnknown",
  "diagnosis.cause.capacity_exhausted": "causeCapacityExhausted", "diagnosis.cause.capacity_risk": "causeCapacityRisk",
  "diagnosis.cause.capacity_unknown": "causeCapacityUnknown", "diagnosis.cause.queue_not_converging": "causeQueueNotConverging",
  "diagnosis.cause.queue_growing": "causeQueueGrowing", "diagnosis.cause.queue_unknown": "causeQueueUnknown",
  "diagnosis.cause.dependency_unavailable": "causeDependencyUnavailable", "diagnosis.cause.dependency_degraded": "causeDependencyDegraded",
  "diagnosis.cause.dependency_unknown": "causeDependencyUnknown", "diagnosis.cause.slo_below_objective": "causeSLOBelowObjective",
  "diagnosis.cause.slo_unknown": "causeSLOUnknown",
};
const diagnosisImpactKeys: Record<string, MessageKey> = {
  "diagnosis.impact.visibility_unknown": "impactVisibilityUnknown", "diagnosis.impact.operations_unavailable": "impactOperationsUnavailable",
  "diagnosis.impact.performance_degraded": "impactPerformanceDegraded", "diagnosis.impact.capacity_exhaustion": "impactCapacityExhaustion",
  "diagnosis.impact.work_delayed": "impactWorkDelayed", "diagnosis.impact.dependency_failure": "impactDependencyFailure",
  "diagnosis.impact.service_level_risk": "impactServiceLevelRisk",
};
const diagnosisNextKeys: Record<string, MessageKey> = {
  "diagnosis.next.verify_target": "nextVerifyTarget", "diagnosis.next.refresh_evidence": "nextRefreshEvidence",
  "diagnosis.next.inspect_owner": "nextInspectOwner", "diagnosis.next.open_runbook": "nextOpenRunbook",
  "diagnosis.next.review_capacity": "nextReviewCapacity", "diagnosis.next.expand_capacity": "nextExpandCapacity",
  "diagnosis.next.stabilize_queue": "nextStabilizeQueue", "diagnosis.next.repair_dependency": "nextRepairDependency",
  "diagnosis.next.inspect_slo": "nextInspectSLO",
};

function diagnosisCopy(value: DiagnosisCandidate, i18n: ReturnType<typeof createI18n>): { cause: string; impact: string; immediateAction: string; longTermAction: string } {
  return {
    cause: i18n.t(diagnosisCauseKeys[value.reasonCode] ?? "diagnosisUnknownCause"),
    impact: i18n.t(diagnosisImpactKeys[value.businessImpactCode] ?? "diagnosisUnknownImpact"),
    immediateAction: i18n.t(diagnosisNextKeys[value.immediateActionCode] ?? "diagnosisUnknownNext"),
    longTermAction: i18n.t(diagnosisNextKeys[value.longTermActionCode] ?? "diagnosisUnknownNext"),
  };
}

function confidenceLabel(value: DiagnosisCandidate["confidence"], i18n: ReturnType<typeof createI18n>): string {
  return i18n.t(value === "high" ? "confidenceHigh" : value === "medium" ? "confidenceMedium" : "confidenceUnknown");
}

function exclusionLabel(value: string, i18n: ReturnType<typeof createI18n>): string {
  return i18n.t(value === "diagnosis.exclusion.aggregate_superseded" ? "exclusionAggregateSuperseded" : "exclusionEvidenceNotActionable");
}

const alertImpactKeys: Record<string, MessageKey> = {
  monitoring_evidence_unavailable: "alertImpactEvidenceUnavailable",
  monitoring_operations_at_risk: "alertImpactOperationsAtRisk",
  monitoring_operations_unavailable: "alertImpactOperationsUnavailable",
  deterministic_diagnosis_stale: "alertImpactDiagnosisStale",
};

function alertImpact(value: ActiveAlert, i18n: ReturnType<typeof createI18n>): string {
  return i18n.t(alertImpactKeys[value.businessImpact ?? ""] ?? "alertImpactUnknown");
}
