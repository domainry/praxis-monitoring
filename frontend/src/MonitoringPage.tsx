import { Checkbox } from "./components/ui";
import { AlertAdvice, alertTitle, planImpact } from "./AlertAdvice";
import { reading } from "./presenters";
import { Distribution, Matrix, ObjectiveChart, DependencyChart, QueueChart, EventChart, Split, WindowChart, wording } from "./components/MonitoringCharts";
import { TrendPanel, record, type Sample } from "./components/LiveTrend";
import { DiagnosisAdvisory } from "./DiagnosisAdvisory";
import { TraceTreeViewer } from "./TraceTreeViewer";
import { Bell, Route, Activity, AlertTriangle, ArrowRight, CheckCircle2, CircleHelp, Database, ExternalLink, Gauge, MessageSquareText, RefreshCw, Server, ShieldCheck, Wrench } from "lucide-react";
import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import type { MonitoringView, PraxisMonitoringHost } from "./contracts";
import { monitoringCapabilities } from "./contracts";
import { CapacityChart } from "./components/CapacityChart";
import { SignalList } from "./components/SignalList";
import { CapacityTable } from "./components/CapacityTable";
import { Button, Dialog, Drawer, Input, RowActions, Select, SelectOption, Textarea, type RowActionItem } from "./components/ui";
import { createI18n } from "./i18n";
import { diagnosisGuide, failureMessage } from "./remediation";
import type { MessageKey } from "./locales/types";
import { traceIDPattern, acknowledgeAlert, appendOperatorNote, cancelMaintenance, createMaintenance, readDiagnosisLink, readExpertLink, readIncidentTimeline, readMaintenance, readOverview, type ActiveAlert, type DiagnosisCandidate, type DiagnosisReport, type ExpertLink, type ExpertLinkKind, type IncidentTimeline, type MaintenanceWindow, type Overview, type PipelineComponent, type SLOInput } from "./project-client";
import { MetricName } from "./components/MetricName";
import { evidenceName, metricName, formatDuration, formatValue, signalLabel, sloMetrics } from "./presenters";
import { useId } from "react";

export function MonitoringPage({ host, view }: { host: PraxisMonitoringHost; view: MonitoringView }) {
  const i18n = useMemo(() => createI18n(host.locale), [host.locale]);
  const [state, setState] = useState<{ status: "loading" | "ready" | "error"; value?: Overview; error?: unknown }>({ status: "loading" });
  const [selected, setSelected] = useState<DiagnosisCandidate>();
  const [snapshots, setSnapshots] = useState<{time:string; item:DiagnosisCandidate}[]>([]);
  const [selectedAlert, setSelectedAlert] = useState<ActiveAlert>();
  const [inspectedSignal, setInspectedSignal] = useState<{ title: string; subtitle: string; facts: Array<[string, ReactNode]> }>();
  const [maintenanceOpen, setMaintenanceOpen] = useState<boolean | ActiveAlert>(false);
  const [maintenanceRevision, setMaintenanceRevision] = useState(0);
  const [live,setLive]=useState(true);
  const [samples,setSamples]=useState<Sample[]>([]);
  const [refreshing, setRefreshing] = useState(false);
  const load = useCallback((signal?: AbortSignal) => {
    setRefreshing(true);
    setState((current) => ({ status: current.value ? "ready" : "loading", value: current.value }));
    return readOverview(host, signal).then((value) => {
      if (signal?.aborted) return;
      setState({ status: "ready", value });
      if (view==="overview") setSamples(previous=>record(previous,value));
    }).catch((error: unknown) => {
      if (signal?.aborted) return;
      setState({ status: "error", error });
    }).finally(() => { if (!signal?.aborted) setRefreshing(false); });
  }, [host,view]);
  useEffect(() => {
    const controller = new AbortController();
    setSamples([]);
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);
  useEffect(()=>{
    if(view!=="overview" || !live || refreshing || state.status!=="ready" || selected || maintenanceOpen) return;
    const timer=window.setInterval(()=>{if(!document.hidden) void load();},30000);
    return ()=>window.clearInterval(timer);
  },[view,live,refreshing,state.status,selected,maintenanceOpen,load]);

  if (state.status === "loading") return <ModuleState icon={<Activity />} text={i18n.t("loading")} />;
  if (state.status === "error" || !state.value) return <ModuleState error icon={<AlertTriangle />} text={failureMessage(state.error, i18n)} action={<Button variant="outline" onClick={() => void load()}>{i18n.t("retry")}</Button>} />;
  const overview = state.value;
  const conclusion = overview.status === "critical" ? i18n.t("criticalConclusion") : overview.status === "degraded" ? (overview.diagnosis.status === "incomplete" || overview.unknownOwnerCount > 0 ? i18n.t("unknownConclusion") : i18n.t("degradedConclusion")) : i18n.t("systemConverged");
  return <section className="pm-page">
    <header className="pm-page-header">
      <div className="praxis-title">
        <h1>{pageTitle(view, i18n.t)}</h1>
        <praxis-tip
          label={pageTitle(view, i18n.t)}
          text={[i18n.t(descriptions[view]), view === "pipeline" ? i18n.t("pipelineIsolation") : ""].filter(Boolean).join("\n\n")}
        />
      </div>
      <div className="pm-header-actions">
        <span>{i18n.t("observed")} <time dateTime={overview.generatedAt}>{i18n.date(overview.generatedAt)}</time></span>
        {view==="overview" && <label className="pm-live-switch"><Checkbox checked={live} onChange={e=>setLive(e.target.checked)}/>
          {wording(i18n,"每 30 秒刷新","Refresh every 30s","30秒ごとに更新")}</label>}
        <Button variant="outline" disabled={refreshing} onClick={() => { void load(); if (view === "controls") setMaintenanceRevision(value => value + 1); }}>
          <RefreshCw />{refreshing ? i18n.t("loading") : i18n.t("refresh")}
        </Button>
        {(view === "controls" || view === "alerts" || view === "overview") && host.hasCapability(monitoringCapabilities.maintenance) && <Button onClick={() => setMaintenanceOpen(true)}><Wrench />{i18n.t("createMaintenance")}</Button>}
      </div>
    </header>
    {view === "overview" && <OverviewSurface host={host} samples={samples} overview={overview} conclusion={conclusion} i18n={i18n} onSelect={setSelected} />}
    {view === "capacity" && <section className="pm-evidence-section">

      {!overview.capacities.length && <Empty text={i18n.t("noRatio")}/>}
      {overview.capacities.length > 0 && <SignalList values={overview.capacities} chart={items=><Split><Distribution states={items.map(reading)} i={i18n}/><section className="pm-viz"><h3>{i18n.t("usageRanking")}</h3><CapacityChart values={items} i18n={i18n}/></section></Split>} i18n={i18n} search={signalKey} status={reading}>
        {items => <CapacityTable values={items} i18n={i18n} onInspect={(value) => setInspectedSignal({
          title: metricName(value.key, i18n),
          subtitle: metricName(value.owner, i18n),
          facts: [
            [i18n.t("owner"), metricName(value.owner, i18n)],
            [i18n.t("signal"), <code>{value.key}</code>],
            [i18n.t("state"), signalLabel(reading(value), i18n)],
            [i18n.t("current"), formatValue(value.current, value.meta.unit, i18n)],
            [i18n.t("limit"), formatValue(value.effectiveLimit, value.meta.unit, i18n)],
            [i18n.t("headroom"), formatValue(value.headroom, value.meta.unit, i18n)],
            [i18n.t("horizon"), formatDuration(value.exhaustionETASeconds, i18n)],
          ],
        })} />}
      </SignalList>}
    </section>}
    {view === "queues" && <QueueSurface overview={overview} i18n={i18n} onInspect={setInspectedSignal} />}
    {view === "dependencies" && <DependencySurface overview={overview} i18n={i18n} onInspect={setInspectedSignal} />}
    {view === "slo" && <SLOSurface values={overview.sloInputs} i18n={i18n} onInspect={setInspectedSignal} />}
    {view === "alerts" && <AlertSurface overview={overview} i18n={i18n} onSelect={setSelectedAlert} />}
    {view === "diagnosis" && <DiagnosisSurface host={host} generatedAt={overview.generatedAt} snapshots={snapshots} report={overview.diagnosis} i18n={i18n} onSelect={setSelected} />}
    {view === "services" && <ServiceSurface overview={overview} i18n={i18n} onSelect={setSelected} />}
    {view === "traces" && (overview.expertLinksConfigured
      ? <TraceEntrySurface host={host} overview={overview} />
      : <section className="pm-evidence-section"><ModuleState icon={<Route aria-hidden="true" />} title={i18n.t("traceMissing")} text={i18n.t("grafanaNotConfigured")} /></section>)}
    {view === "controls" && <ControlsSurface host={host} revision={maintenanceRevision} />}
    {view === "pipeline" && <PipelineSurface overview={overview} i18n={i18n} />}
    <Drawer open={selected !== undefined && !selectedAlert} onOpenChange={(open) => { if (!open) setSelected(undefined); }} title={i18n.t("details")} collapseLabel={i18n.t("collapse")}>
      {selected && <DiagnosisDrawer key={selected.candidateId} alerts={overview.alerts.items} onAlert={setSelectedAlert} onSave={view==="diagnosis" ? item => setSnapshots(prev=>[{time:new Date().toISOString(),item},...prev].slice(0,20)) : undefined} host={host} expertLinksConfigured={overview.expertLinksConfigured} diagnosis={selected} i18n={i18n} />}
    </Drawer>
    <Drawer open={selectedAlert !== undefined} onOpenChange={(open) => { if (!open) setSelectedAlert(undefined); }} title={i18n.t("alertDetails")} collapseLabel={i18n.t("collapse")}>
      {selectedAlert && <AlertDrawer key={selectedAlert.fingerprint + selectedAlert.startsAt} host={host} alert={selectedAlert} i18n={i18n} onMaintenance={() => setMaintenanceOpen(selectedAlert)} />}
    </Drawer>
    <Drawer open={inspectedSignal !== undefined} onOpenChange={(open) => { if (!open) setInspectedSignal(undefined); }} title={inspectedSignal?.title ?? i18n.t("viewDetails")} collapseLabel={i18n.t("collapse")}>
      {inspectedSignal && <div className="pm-drawer-body"><p>{inspectedSignal.subtitle}</p><dl>{inspectedSignal.facts.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl></div>}
    </Drawer>
    {maintenanceOpen && <MaintenanceDialog source={typeof maintenanceOpen === "object" ? maintenanceOpen : undefined} host={host} overview={overview} open onOpenChange={setMaintenanceOpen} onComplete={() => { setMaintenanceOpen(false); setMaintenanceRevision((value) => value + 1); void load(); }} />}
  </section>;
}

const descriptions: Record<MonitoringView, MessageKey> = {
  overview: "subtitle", capacity: "capacityDescription", queues: "queueHelp", dependencies: "dependencyHelp",
  slo: "sloDescription", alerts: "alertsDescription", diagnosis: "diagnosisDescription", services: "serviceHelp",
  traces: "tracesHelp", controls: "controlsHelp", pipeline: "pipelineHelp",
};

function signalKey(item: { owner: string; key: string }) { return item.owner + " " + item.key; }

function serviceOwners(overview: Overview) {
  return [...new Set([...overview.capacities, ...overview.queues, ...overview.dependencies,
    ...overview.sloInputs, ...overview.diagnosis.candidates, ...overview.alerts.items].map(item => item.owner))].sort();
}

function OverviewSurface({ host, samples, overview, conclusion, i18n, onSelect }: { host:PraxisMonitoringHost; samples:Sample[]; overview: Overview; conclusion: string; i18n: ReturnType<typeof createI18n>; onSelect(value: DiagnosisCandidate): void }) {
  const activeCauses = overview.diagnosis.candidates.filter(candidate => candidate.exclusions.length === 0);
  const primaryImpact = overview.diagnosis.primaryCandidate ? diagnosisCopy(overview.diagnosis.primaryCandidate, i18n).impact : i18n.t("incidentEmpty");
  return <div className="pm-overview-grid">
    <section className={`pm-conclusion pm-conclusion-${overview.status}`}><div className="pm-conclusion-copy"><span className="pm-conclusion-icon">{overview.status === "healthy" ? <CheckCircle2 /> : <AlertTriangle />}</span><div><p>{signalLabel(overview.status, i18n)}</p><h2>{conclusion}</h2><span>{primaryImpact}</span></div></div><div className="pm-facts"><Fact label={i18n.t("activeFindings")} value={activeCauses.length + overview.alerts.items.length} /><Fact label={i18n.t("healthyOwners")} value={overview.healthyOwnerCount} /><Fact label={i18n.t("unknownSignals")} value={overview.unknownOwnerCount} /><Fact label={i18n.t("targets")} value={overview.targetCount} /></div></section>
    <TrendPanel host={host} samples={samples} i={i18n}/>
    <Matrix overview={overview} owners={serviceOwners(overview)} i={i18n}/>
    <Distribution i={i18n} title={i18n.t("dependencies")} states={overview.dependencies.map(reading)}/>
    <section className="pm-incident-rail"><SectionHeader icon={<AlertTriangle />} title={i18n.t("incidentRail")} />{activeCauses.length === 0 ? <Empty text={i18n.t("noActiveCauses")} /> : activeCauses.slice(0, 4).map((value) => { const cause = diagnosisCopy(value, i18n).cause; return <Button unstyled className="pm-finding" key={value.candidateId} title={cause} onClick={() => onSelect(value)}><Status i18n={i18n} severity={value.severity} value={value.severity} /><strong>{cause}</strong><small>{metricName(value.owner, i18n)} · {metricName(value.component, i18n)} · {i18n.t("confidence")} {confidenceLabel(value.confidence, i18n)}</small><ArrowRight /></Button>; })}</section>
    <section className="pm-capacity-region">
      <SectionHeader icon={<Gauge />} title={i18n.t("usageRanking")} />
      <CapacityChart values={overview.capacities} i18n={i18n} />
    </section>

  </div>;
}

function dependencyRank(state: string) {
  return ["unavailable", "degraded", "unknown", "available", "not_configured"].indexOf(state);
}

type SignalInspectorDetail = { title: string; subtitle: string; facts: Array<[string, ReactNode]> };

function QueueSurface({ overview, i18n, onInspect }: { overview: Overview; i18n: ReturnType<typeof createI18n>; onInspect(detail: SignalInspectorDetail): void }) {
  return <section className="pm-evidence-section">
    {overview.queues.length === 0 ? <Empty text={i18n.t("queuesEmpty")} /> :
      <SignalList values={overview.queues} chart={items=><QueueChart items={items} i={i18n}/>} i18n={i18n} search={signalKey} status={reading}>
        {items => <SignalTable i18n={i18n} columns={["owner", "signal", "state", "depth", "oldest", "drain"]} values={items}
          onInspect={(value) => onInspect({
            title: metricName(value.key, i18n),
            subtitle: metricName(value.owner, i18n),
            facts: [
              [i18n.t("owner"), metricName(value.owner, i18n)],
              [i18n.t("signal"), <code>{value.key}</code>],
              [i18n.t("state"), signalLabel(reading(value), i18n)],
              [i18n.t("depth"), formatValue(value.depth, value.meta.unit, i18n)],
              [i18n.t("oldest"), formatDuration(value.oldestAgeSeconds, i18n)],
              [i18n.t("drain"), formatDuration(value.drainETASeconds, i18n)],
            ],
          })}
          cells={value => [
            <strong>{metricName(value.owner, i18n)}</strong>, <MetricName name={value.key} i18n={i18n} />,
            <Status i18n={i18n} severity={queueSeverity(reading(value))} value={reading(value)} />,
            formatValue(value.depth, value.meta.unit, i18n), formatDuration(value.oldestAgeSeconds, i18n), formatDuration(value.drainETASeconds, i18n)
          ]} />}
      </SignalList>}
  </section>;
}

function SignalTable<T extends { owner: string; key: string }>({ i18n, columns, values, cells, onInspect }: {
  i18n: ReturnType<typeof createI18n>; columns: MessageKey[]; values: T[]; cells: (item: T) => ReactNode[]; onInspect?: (item: T) => void;
}) {
  return <div className="pm-table-wrap" data-praxis-records>
    <table className="pm-table">
      <thead><tr>{columns.map(key => <th scope="col" key={key}>{i18n.t(key)}</th>)}</tr></thead>
      <tbody>{values.map(item => <tr key={signalKey(item)} className={onInspect ? "pm-clickable-row" : undefined} onClick={onInspect ? () => onInspect(item) : undefined}>
        {cells(item).map((cell, index) => <td key={columns[index]} data-label={i18n.t(columns[index])}>{cell}</td>)}
        
      </tr>)}</tbody>
    </table>
  </div>;
}

function DependencySurface({ overview, i18n, onInspect }: { overview: Overview; i18n: ReturnType<typeof createI18n>; onInspect(detail: SignalInspectorDetail): void }) {
  const dependencies = overview.dependencies.slice().sort((a, b) => dependencyRank(a.state) - dependencyRank(b.state) || Number(b.required) - Number(a.required));
  return <section className="pm-evidence-section">
    {dependencies.length === 0 ? <Empty text={i18n.t("dependenciesEmpty")} /> :
      <SignalList values={dependencies} chart={items=><DependencyChart items={items} i={i18n}/>} i18n={i18n} search={item => signalKey(item) + " " + item.kind} status={reading}>
        {items => <SignalTable i18n={i18n} columns={["owner", "dependency", "state", "latency", "errorRate"]} values={items}
          onInspect={(value) => onInspect({
            title: metricName(value.key, i18n),
            subtitle: metricName(value.owner, i18n),
            facts: [
              [i18n.t("owner"), metricName(value.owner, i18n)],
              [i18n.t("dependency"), <code>{value.key}</code>],
              [i18n.t("state"), signalLabel(reading(value), i18n)],
              [i18n.t("latency"), value.latencySeconds === undefined ? "—" : i18n.number(value.latencySeconds * 1000, 2) + " ms"],
              [i18n.t("errorRate"), formatRatio(value.errorRatio, i18n)],
            ],
          })}
          cells={value => [
            <strong>{metricName(value.owner, i18n)}</strong>,
            <div><MetricName name={value.key} i18n={i18n} /><small title={value.kind}>{i18n.t(value.required ? "required" : "optional")}</small></div>,
            <Status i18n={i18n} severity={dependencySeverity(reading(value))} value={reading(value)} />,
            value.latencySeconds === undefined ? "—" : i18n.number(value.latencySeconds * 1000, 2) + " ms",
            formatRatio(value.errorRatio, i18n)
          ]} />}
      </SignalList>}
  </section>;
}

function SLOSurface({ values, i18n, onInspect }: { values: SLOInput[]; i18n: ReturnType<typeof createI18n>; onInspect(detail: SignalInspectorDetail): void }) {
  const data = values.map(item => ({ ...item, ...sloMetrics(item) }))
    .sort((a, b) => Number(b.state === "below_objective") - Number(a.state === "below_objective"));
  return <section className="pm-evidence-section">
    {data.length === 0 ? <Empty text={i18n.t("sloEmpty")} /> :
      <SignalList values={data} chart={items=><ObjectiveChart items={items} i={i18n}/>} i18n={i18n} search={signalKey} status={item => item.state}>
        {items => <SignalTable i18n={i18n} columns={["owner", "signal", "state", "objective", "successRatio", "badEvents", "budgetBurn"]} values={items}
          onInspect={(value) => onInspect({
            title: metricName(value.key, i18n),
            subtitle: metricName(value.owner, i18n),
            facts: [
              [i18n.t("owner"), metricName(value.owner, i18n)],
              [i18n.t("signal"), <code>{value.key}</code>],
              [i18n.t("state"), signalLabel(value.state, i18n)],
              [i18n.t("objective"), formatRatio(value.objective, i18n)],
              [i18n.t("successRatio"), formatRatio(value.success, i18n)],
              [i18n.t("badEvents"), formatValue(value.bad, value.meta.unit, i18n)],
              [i18n.t("budgetBurn"), value.burn === undefined ? "—" : i18n.number(value.burn, 2) + "×"],
            ],
          })}
          cells={value => [
            <strong>{metricName(value.owner, i18n)}</strong>, <MetricName name={value.key} i18n={i18n} />,
            <Status i18n={i18n} severity={value.state === "below_objective" ? "critical" : value.state === "within_objective" ? "info" : "unknown"} value={value.state} />,
            formatRatio(value.objective, i18n), formatRatio(value.success, i18n), formatValue(value.bad, value.meta.unit, i18n),
            value.burn === undefined ? "—" : i18n.number(value.burn, 2) + "×"
          ]} />}
      </SignalList>}
  </section>;
}

function formatRatio(value: number | undefined, i18n: ReturnType<typeof createI18n>): string { return value === undefined ? "—" : `${i18n.number(value * 100, 3)}%`; }

function DiagnosisSurface({ host, generatedAt, snapshots, report, i18n, onSelect }: {
  host: PraxisMonitoringHost;
  generatedAt: string;
  snapshots: {time:string; item:DiagnosisCandidate}[];
  report: DiagnosisReport; i18n: ReturnType<typeof createI18n>; onSelect(value: DiagnosisCandidate): void }) {
  const [tab, setTab] = useState(0);
  const id = useId();
  const labels = [
    wording(i18n,"诊断概览","Overview","概要"),
    wording(i18n,"故障明细","Findings","診断項目"),
    wording(i18n,"诊断快照","Snapshots","スナップショット"),
  ];
  const panel = (index:number) => ({
    role:"tabpanel", id:id+"-panel-"+index, "aria-labelledby":id+"-tab-"+index, hidden:tab!==index,
  });
  return <>
    <div className="pm-diag-tabs" role="tablist" aria-label={i18n.t("diagnosis")}>
      {labels.map((label,index)=><Button unstyled type="button" role="tab" key={index}
        id={id+"-tab-"+index} aria-controls={id+"-panel-"+index}
        aria-selected={tab===index} tabIndex={tab===index?0:-1}
        onClick={()=>setTab(index)} onKeyDown={event=>{
          const next = ({Home:0,End:2,ArrowLeft:(index+2)%3,ArrowRight:(index+1)%3} as Record<string,number>)[event.key];
          if(typeof next!=="number") return;
          event.preventDefault();
          setTab(next);
          event.currentTarget.parentElement?.querySelectorAll("button")[next]?.focus();
        }}>{label}{index>0 && <span>{index===1?report.candidates.length:snapshots.length}</span>}</Button>)}
    </div>
    <div {...panel(0)}>
      <DiagnosisAdvisory key={generatedAt} host={host} onSelect={onSelect} />
      <section className="pm-evidence-section"><div className="pm-diagnosis-summary"><span>{i18n.t("diagnosisStatus")}</span><Status i18n={i18n} severity={report.status === "critical" ? "critical" : report.status === "degraded" ? "warning" : report.status === "incomplete" ? "unknown" : "info"} value={report.status} />{report.primaryCandidate && <Button unstyled onClick={() => onSelect(report.primaryCandidate!)}><strong>{i18n.t("primaryCandidate")}</strong><span>{diagnosisCopy(report.primaryCandidate, i18n).cause}</span><span className="pm-owner-name" title={report.primaryCandidate.component}>{metricName(report.primaryCandidate.component, i18n)}</span></Button>}</div>
        {report.candidates.length>0 && tab===0 && <EventChart items={report.candidates} i={i18n}/>}
        <Button variant="outline" onClick={()=>setTab(1)}>{labels[1]} <ArrowRight size={16}/></Button>
      </section>
    </div>
    <div {...panel(1)} className="pm-evidence-section">
      <SignalList values={report.candidates} i18n={i18n} status={item => item.severity} search={item => [item.owner, item.component, item.code, item.candidateId, metricName(item.owner, i18n), metricName(item.component, i18n), diagnosisCopy(item, i18n).cause].join(" ")}>
    {items => <div className="pm-diagnosis-list">{items.map((value) => { const copy = diagnosisCopy(value, i18n); return <Button unstyled key={value.candidateId} onClick={() => onSelect(value)}><Status i18n={i18n} severity={value.severity} value={value.severity} /><span><strong>{metricName(value.component, i18n)} · {copy.cause}</strong><small>{copy.impact} · {i18n.t("confidence")}: {confidenceLabel(value.confidence, i18n)}{value.exclusions.length > 0 ? ` · ${i18n.t("excluded")}` : ""}</small></span><span className="pm-owner-name" title={value.owner}>{metricName(value.owner, i18n)}</span><ArrowRight /></Button>; })}</div>}</SignalList>{report.candidates.length === 0 && <Empty text={i18n.t("incidentEmpty")} />}
    </div>
    <div {...panel(2)} className="pm-evidence-section">
      <p className="pm-snapshot-note">{wording(i18n,"在故障详情中保存快照。仅保留最近 20 条，刷新浏览器或离开页面后清空。","Save snapshots from finding details. The latest 20 are kept until you reload or leave this page.","詳細から保存できます。最新20件を保持し、再読み込みやページ移動で消去します。")}</p>
      <div className="pm-diagnosis-list">{snapshots.map(({time,item},index)=>
        <Button unstyled key={time+index} onClick={()=>onSelect(item)}>
          <Status i18n={i18n} severity={item.severity} value={item.severity}/>
          <strong>{diagnosisCopy(item,i18n).cause}</strong><time>{i18n.date(time)}</time><ArrowRight/>
        </Button>)}</div>
    </div>
  </>;
}

function DiagnosisDrawer({ alerts, onAlert, onSave, host, diagnosis, i18n, expertLinksConfigured }: { alerts: ActiveAlert[]; onAlert(alert: ActiveAlert): void; onSave?:(item:DiagnosisCandidate)=>void; host: PraxisMonitoringHost; expertLinksConfigured: boolean; diagnosis: DiagnosisCandidate; i18n: ReturnType<typeof createI18n> }) {
  const copy = diagnosisCopy(diagnosis, i18n);
  const [saved,setSaved] = useState(false);
  return <div className="pm-drawer-body">
    <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: "8px", flexWrap: "wrap" }}>
      <Status i18n={i18n} severity={diagnosis.severity} value={diagnosis.severity} />
      {onSave && <Button variant="outline" disabled={saved} onClick={()=>{onSave(diagnosis); setSaved(true)}}>
        {saved ? wording(i18n,"已暂存","Saved","保存済み") : wording(i18n,"暂存诊断快照","Save temporary snapshot","一時保存")}
      </Button>}
    </div>
    <h2>{metricName(diagnosis.component, i18n)} · {copy.cause}</h2>
    <p>{copy.impact}</p>
    <div className="pm-failure-source">
      <span>{metricName(diagnosis.owner, i18n)} · {i18n.date(diagnosis.observedAt)}</span>
      <span>{i18n.t("failureCode")} <code>{diagnosis.code}</code></span>
    </div>
    <section className="pm-next-steps">
      <h3>{i18n.t("guideTitle")}</h3>
      <ol>
        <li><strong>{i18n.t("checkStep")}</strong> {copy.check}</li>
        <li><strong>{i18n.t("fixStep")}</strong> {copy.resolve}</li>
        <li><strong>{i18n.t("verifyStep")}</strong> {copy.verify}</li>
      </ol>
    </section>
    <dl>
      <div><dt>{i18n.t("findingId")}</dt><dd><code>{diagnosis.candidateId}</code></dd></div>
      <div><dt>{i18n.t("signal")}</dt><dd><MetricName name={diagnosis.component} i18n={i18n} /></dd></div>
      <div><dt>{i18n.t("confidence")}</dt><dd>{confidenceLabel(diagnosis.confidence, i18n)}</dd></div><div><dt>{i18n.t("directEvidence")}</dt><dd>{diagnosis.directEvidence.map(value => <div key={value.kind + ":" + value.key}><span>{metricName(value.key, i18n)} · {signalLabel(value.state, i18n)}</span><code>{value.kind}:{value.key} · {value.state}</code></div>)}</dd></div><div><dt>{i18n.t("correlativeEvidence")}</dt><dd>{diagnosis.correlativeEvidence.length > 0 ? diagnosis.correlativeEvidence.map(value => {
      const current = alerts.find(item => item.fingerprint === value.alertFingerprint && item.owner === value.owner &&
        item.alertName === value.alertName && Date.parse(item.startsAt) <= Date.parse(value.observedAt));
      return <div key={value.alertFingerprint}>
        {current ? <Button unstyled className="pm-related-alert" onClick={() => onAlert(current)}>{alertTitle(current, i18n)} <ArrowRight size={15}/></Button> : value.alertName}
        <div><code>{value.alertFingerprint}</code></div>
      </div>;
    }) : i18n.t("none")}</dd></div></dl>{diagnosis.exclusions.length > 0 && <section className="pm-exclusions"><h3>{i18n.t("exclusions")}</h3><ul>{diagnosis.exclusions.map((value) => <li key={`${value.code}:${value.relatedCandidateId ?? "none"}`}>{exclusionLabel(value.code, i18n)}{value.relatedCandidateId ? ` · ${value.relatedCandidateId}` : ""}</li>)}</ul></section>}{diagnosis.directEvidence.some((item) => item.values.length > 0) && <ul className="pm-evidence-values">{diagnosis.directEvidence.flatMap((item) => item.values.map((value) => <li key={`${item.kind}:${item.key}:${value.key}`}><span title={value.key}>{evidenceName(value.key, i18n)}</span><strong title={String(value.value) + " " + value.unit}>{value.unit === "seconds" ? formatDuration(value.value, i18n) : value.unit === "ratio" ? formatRatio(value.value, i18n) : formatValue(value.value, value.unit, i18n)}</strong></li>))}</ul>}
    {expertLinksConfigured && host.hasCapability(monitoringCapabilities.expertLink) && <DiagnosisEvidenceLinks host={host} diagnosis={diagnosis} i18n={i18n} />}</div>;
}

async function openGrafana(load: () => Promise<ExpertLink>) {
  // Reserve the tab during the user gesture, before the authorized query returns.
  const tab = window.open("about:blank", "_blank");
  try {
    if (tab) tab.opener = null;
    const { url } = await load();
    if (!tab) window.location.assign(url);
    else if (!tab.closed) tab.location.replace(url);
  } catch (error) {
    tab?.close();
    throw error;
  }
}

function DiagnosisEvidenceLinks({ host, diagnosis, i18n }: { host: PraxisMonitoringHost; diagnosis: DiagnosisCandidate; i18n: ReturnType<typeof createI18n> }) {
  const [state, setState] = useState<{ status: "idle" | "loading" | "error"; kind?: ExpertLinkKind; error?: unknown }>({ status: "idle" });
  const allowed = host.hasCapability(monitoringCapabilities.expertLink);
  async function openQuery(kind: ExpertLinkKind) {
    setState({ status: "loading", kind });
    try {
      await openGrafana(() => readDiagnosisLink(host, diagnosis.candidateId, kind));
      setState({ status: "idle" });
    } catch (error) {
      setState({ status: "error", kind, error });
    }
  }
  if (!diagnosis.traceQuery && !diagnosis.logQuery) return null;
  function action(kind: ExpertLinkKind) {
    const opening = state.status === "loading" && state.kind === kind;
    return <Button variant="outline" disabled={!allowed || state.status === "loading"} onClick={() => void openQuery(kind)}>
      {opening ? i18n.t("openingGrafana") : i18n.t(kind === "trace" ? "traceView" : "logView")}<ExternalLink />
    </Button>;
  }
  return <section className="pm-diagnosis-links">
    <h3 className="praxis-title">{i18n.t("serverOwnedQuery")}<praxis-tip label={i18n.t("serverOwnedQuery")} text={i18n.t("diagnosisQueryHelp")} /></h3>
    <div>{diagnosis.traceQuery && action("trace")}{diagnosis.logQuery && action("logs")}</div>
    {!allowed && <p className="pm-form-error">{i18n.t("noAccess")}</p>}
    {state.status === "error" && <p className="pm-form-error" role="alert">{failureMessage(state.error, i18n)}</p>}
  </section>;
}

function AlertSurface({ overview, i18n, onSelect }: { overview: Overview; i18n: ReturnType<typeof createI18n>; onSelect(value: ActiveAlert): void }) {
  if (overview.alerts.availability === "not_configured") return <section className="pm-evidence-section"><ModuleState icon={<Bell aria-hidden="true" />} title={i18n.t("alertMissing")} text={i18n.t("alertFeedNotConfigured")} /></section>;
  if (overview.alerts.availability === "unavailable") return <section className="pm-evidence-section"><ModuleState error icon={<AlertTriangle />} text={i18n.t("alertFeedUnavailable")} /></section>;
  return <section className="pm-evidence-section"><SignalList values={overview.alerts.items} chart={items=><EventChart items={items} i={i18n}/>} i18n={i18n} status={item => item.state} search={item => [item.owner, item.service, item.alertName, item.fingerprint, alertTitle(item, i18n), alertImpact(item, i18n)].join(" ")}>
    {items => <div className="pm-diagnosis-list">{items.map((value) => <Button unstyled key={value.fingerprint} onClick={() => onSelect(value)}><Status i18n={i18n} severity={value.severity} value={value.severity} /><span><strong>{alertTitle(value, i18n)}</strong><small>{signalLabel(value.state, i18n)} · {alertImpact(value, i18n)}</small></span><span className="pm-owner-name" title={value.owner}>{metricName(value.owner, i18n)}</span><ArrowRight /></Button>)}</div>}</SignalList>{overview.alerts.items.length === 0 && <Empty text={i18n.t("alertFeedEmpty")} />}</section>;
}

function AlertDrawer({ host, alert, i18n, onMaintenance }: { host: PraxisMonitoringHost; alert: ActiveAlert; i18n: ReturnType<typeof createI18n>; onMaintenance(): void }) {
  const [timeline, setTimeline] = useState<{ status: "loading" | "ready" | "error"; error?: unknown; value?: IncidentTimeline }>({ status: "loading" });
  const [body, setBody] = useState("");
  const [failure, setFailure] = useState("");
  const [pending, setPending] = useState<"ack" | "note">();
  const canNote = host.hasCapability(monitoringCapabilities.note);
  const canAck = host.hasCapability(monitoringCapabilities.acknowledge) && timeline.status === "ready" && !timeline.value?.acknowledgement;
  const loadTimeline = useCallback((signal?: AbortSignal) => readIncidentTimeline(host, alert, signal)
    .then((value) => setTimeline({ status: "ready", value }))
    .catch((error: unknown) => { if (!signal?.aborted) setTimeline({ status: "error", error }); }), [host, alert]);
  useEffect(() => { const controller = new AbortController(); void loadTimeline(controller.signal); return () => controller.abort(); }, [loadTimeline]);
  const entries = timeline.value ? [
    ...(timeline.value.acknowledgement ? [{ key: timeline.value.acknowledgement.acknowledgementID, kind: "acknowledgement" as const, body: timeline.value.acknowledgement.reason, actor: timeline.value.acknowledgement.acknowledgedBy, at: timeline.value.acknowledgement.acknowledgedAt }] : []),
    ...timeline.value.notes.map((note) => ({ key: note.noteID, kind: "note" as const, body: note.body, actor: note.createdBy, at: note.createdAt })),
  ].sort((left, right) => Date.parse(right.at) - Date.parse(left.at)) : [];
  async function submit(action: "ack" | "note") {
    if (pending || !body.trim()) return;
    setPending(action);
    setFailure("");
    try {
      if (action === "ack") await acknowledgeAlert(host, alert, body);
      else await appendOperatorNote(host, alert, body);
      setBody("");
      await loadTimeline();
    } catch (error) {
      setFailure(failureMessage(error, i18n, true));
    } finally {
      setPending(undefined);
    }
  }
  return <div className="pm-drawer-body"><Status i18n={i18n} severity={alert.severity} value={alert.severity} /><h2>{alertTitle(alert,i18n)}</h2><p>{alertImpact(alert, i18n)}</p><AlertAdvice key={alert.fingerprint+alert.startsAt} host={host} alert={alert} /><dl><div><dt>{i18n.t("owner")}</dt><dd>{alert.owner}</dd></div>{alert.service && <div><dt>{i18n.t("serviceLabel")}</dt><dd><code>{alert.service}</code></dd></div>}<div><dt>{i18n.t("state")}</dt><dd>{signalLabel(alert.state, i18n)}</dd></div><div><dt>{i18n.t("startedAt")}</dt><dd>{i18n.date(alert.startsAt)}</dd></div><div><dt>{i18n.t("updatedAt")}</dt><dd>{i18n.date(alert.updatedAt)}</dd></div><div><dt>{i18n.t("fingerprint")}</dt><dd><code>{alert.fingerprint}</code></dd></div></dl>
    <div className="pm-form">
      {timeline.value?.acknowledgement && <strong>{i18n.t("acknowledged")}</strong>}
      {(canAck || canNote) && <label>
        <span className="praxis-title">{canAck ? i18n.t("reason") : i18n.t("noteBody")}
          <praxis-tip label={i18n.t("credentialWarning")} text={i18n.t("credentialWarning")} />
        </span>
        <Textarea value={body} disabled={!!pending} maxLength={canNote ? 2000 : 512} rows={3}
          placeholder={canAck ? i18n.t("acknowledgeHelp") : i18n.t("noteHelp")}
          onChange={event => { setBody(event.target.value); setFailure(""); }} />
        {canAck && body.length > 512 && <span>{wording(i18n,"确认理由最多 512 个字符","Acknowledgement reasons are limited to 512 characters","確認理由は512文字以内です")}</span>}
      </label>}
      {failure && <p className="pm-form-error" role="alert">{failure}</p>}
      <div className="pm-drawer-actions">
        {canAck && <Button disabled={!!pending || !body.trim() || body.length > 512} onClick={() => void submit("ack")}>
          {pending === "ack" ? i18n.t("submitting") : i18n.t("acknowledge")}
        </Button>}
        {canNote && <Button variant="outline" disabled={!!pending || timeline.status === "loading" || !body.trim()} onClick={() => void submit("note")}>
          <MessageSquareText />{pending === "note" ? i18n.t("submitting") : i18n.t("addNote")}
        </Button>}
        {host.hasCapability(monitoringCapabilities.maintenance) && <Button variant="outline" onClick={onMaintenance}><Wrench />{i18n.t("createMaintenance")}</Button>}
      </div>
    </div>
    <section className="pm-timeline"><div className="pm-timeline-header"><h3>{i18n.t("operatorTimeline")}</h3>{timeline.status === "error" && <Button variant="ghost" onClick={() => void loadTimeline()}>{i18n.t("retry")}</Button>}</div>{timeline.status === "loading" && <p>{i18n.t("loading")}</p>}{timeline.status === "error" && <p className="pm-form-error">{failureMessage(timeline.error, i18n)}</p>}{timeline.status === "ready" && entries.length === 0 && <p>{i18n.t("timelineEmpty")}</p>}{entries.map((entry) => <article key={entry.key}><span><MessageSquareText /></span><div><strong>{entry.kind === "acknowledgement" ? i18n.t("acknowledged") : i18n.t("operatorNote")}</strong><p>{entry.body}</p><small>{entry.actor} · {i18n.date(entry.at)}</small></div></article>)}</section></div>;
}

function ServiceSurface({ overview, i18n, onSelect }: { overview: Overview; i18n: ReturnType<typeof createI18n>; onSelect(value: DiagnosisCandidate): void }) {
  const owners = serviceOwners(overview).map(owner => {
    const findings = overview.diagnosis.candidates.filter(value => value.owner === owner);
    const strongest = findings.find(value => !value.exclusions.length);
    return { owner, strongest, state: strongest?.severity ?? (findings.length ? "unknown" : "clear") };
  });
  return <section className="pm-evidence-section">
    {!owners.length ? <Empty text={i18n.t("filterEmpty")} /> :
      <SignalList values={owners} chart={items=><Matrix overview={overview} owners={items.map(x=>x.owner)} i={i18n}/>} i18n={i18n} search={item => item.owner} status={item => item.state}>
        {items => <div className="pm-owner-grid">{items.map(({ owner, state, strongest }) =>
          <article key={owner}><Server aria-hidden="true" /><div>
            <strong>{metricName(owner, i18n)}</strong>

            <span>{i18n.t("capacityCount")} {overview.capacities.filter(item => item.owner === owner).length} · {i18n.t("queueCount")} {overview.queues.filter(item => item.owner === owner).length}</span>
          </div><Status i18n={i18n} severity={state} value={state} />
            {strongest && <Button unstyled className="pm-service-link" onClick={() => onSelect(strongest)}>
              <span>{metricName(strongest.component, i18n)} · {diagnosisCopy(strongest, i18n).cause}</span>
              <strong>{i18n.t("serviceFindings")}<ArrowRight size={15} aria-hidden="true" /></strong>
            </Button>}
          </article>
        )}</div>}
      </SignalList>}
  </section>;
}

function PipelineSurface({ overview, i18n }: { overview: Overview; i18n: ReturnType<typeof createI18n> }) {
	const components = Object.fromEntries(overview.pipeline.components.map((value) => [value.key, value])) as Record<PipelineComponent["key"], PipelineComponent>;
	const missing = overview.pipeline.missingComponents ?? overview.pipeline.components.filter((c) => c.state !== "healthy").map((c) => c.key);
	const dataSource = overview.pipeline.dataSource || (overview.pipeline.availability === "available" ? "prometheus" : overview.pipeline.availability);
	const lastSuccessLabel = overview.pipeline.lastSuccessAt ? i18n.date(overview.pipeline.lastSuccessAt) : "—";
	const noEvidence = overview.pipeline.availability !== "available" || overview.pipeline.stale || missing.length > 0 || overview.targetCount === 0;
	return <section className="pm-evidence-section">
    <div className="pm-pipeline-meta" role="status" style={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: "8px", marginBottom: "14px", fontSize: "12.5px" }}>
      <span style={{ display: "inline-flex", alignItems: "center", gap: "6px", padding: "4px 10px", borderRadius: "6px", background: "#f8fafc", border: "1px solid #e2e8f0", color: "#334155" }}>
        <strong style={{ color: "#64748b", fontWeight: 600 }}>Data source</strong> {dataSource}
      </span>
      <span style={{ display: "inline-flex", alignItems: "center", gap: "6px", padding: "4px 10px", borderRadius: "6px", background: "#f8fafc", border: "1px solid #e2e8f0", color: "#334155" }}>
        <strong style={{ color: "#64748b", fontWeight: 600 }}>Last success</strong> {lastSuccessLabel}
      </span>
      <span style={{ display: "inline-flex", alignItems: "center", gap: "6px", padding: "4px 10px", borderRadius: "6px", background: missing.length > 0 ? "#fef2f2" : "#f0fdf4", border: `1px solid ${missing.length > 0 ? "#fecaca" : "#bbf7d0"}`, color: missing.length > 0 ? "#b91c1c" : "#15803d" }}>
        <strong style={{ fontWeight: 600 }}>Missing</strong> {missing.length > 0 ? missing.join(", ") : "none"}
      </span>
    </div>
    {overview.pipeline.availability !== "available" && <p className="pm-pipeline-note" role="status">
      {overview.pipeline.availability === "not_configured" ? i18n.t("pipelineNotConfigured") : i18n.t("pipelineUnavailable")}
    </p>}
    {noEvidence && <p className="pm-pipeline-note" role="alert">
      Evidence incomplete or stale ({missing.length > 0 ? `missing: ${missing.join(", ")}` : "no active samples"}) — never interpret missing samples as zero failures.
    </p>}
    <div className="pm-pipeline-stages">
		<PipelineStage title={i18n.t("pipelineCollection")} items={[components.prometheus, components.collector]} i18n={i18n} />
		<ArrowRight className="pm-pipeline-arrow" />
		<PipelineStage title={i18n.t("pipelineProcessing")} items={[components.alertmanager, components.tempo, components.loki]} i18n={i18n} />
		<ArrowRight className="pm-pipeline-arrow" />
		<PipelineStage title={i18n.t("pipelineExploration")} items={[components.grafana]} i18n={i18n} />
	</div></section>;
}

function PipelineStage({ title, items, i18n }: { title: string; items: PipelineComponent[]; i18n: ReturnType<typeof createI18n> }) {
	return <section className="pm-pipeline-stage"><h3>{title}</h3><div>{items.map((value) => <article key={value.key}><span className="pm-pipeline-component-icon"><Database /></span><div><strong>{pipelineComponentName(value.key, i18n)}</strong><small>{pipelineComponentRole(value.key, i18n)}</small>{value.observedAt && <time dateTime={value.observedAt}>{i18n.date(value.observedAt)}</time>}</div><Status i18n={i18n} severity={value.state === "healthy" ? "info" : value.state === "unavailable" ? "critical" : "unknown"} value={value.state} /></article>)}</div></section>;
}

function pipelineComponentName(value: PipelineComponent["key"], i18n: ReturnType<typeof createI18n>): string {
	const keys: Record<PipelineComponent["key"], MessageKey> = { prometheus: "componentPrometheus", alertmanager: "componentAlertmanager", collector: "componentCollector", tempo: "componentTempo", loki: "componentLoki", grafana: "componentGrafana" };
	return i18n.t(keys[value]);
}

function pipelineComponentRole(value: PipelineComponent["key"], i18n: ReturnType<typeof createI18n>): string {
	const keys: Record<PipelineComponent["key"], MessageKey> = { prometheus: "rolePrometheus", alertmanager: "roleAlertmanager", collector: "roleCollector", tempo: "roleTempo", loki: "roleLoki", grafana: "roleGrafana" };
	return i18n.t(keys[value]);
}

function ControlsSurface({ host, revision }: { host: PraxisMonitoringHost; revision: number }) {
	const i18n = createI18n(host.locale);
	const [page, setPage] = useState(1);
	const [pageSize, setPageSize] = useState(20);
	const [state, setState] = useState<{ status: "loading" | "ready" | "error"; error?: unknown; items: MaintenanceWindow[]; total: number }>({ status: "loading", items: [], total: 0 });
	const [selected, setSelected] = useState<MaintenanceWindow>();
	const [inspected, setInspected] = useState<MaintenanceWindow>();
	const [submitting, setSubmitting] = useState(false);
	const [failure, setFailure] = useState("");
	const load = useCallback((signal?: AbortSignal) => {
		setState((current) => ({ status: current.items.length > 0 ? "ready" : "loading", items: current.items, total: current.total }));
		return readMaintenance(host, page, pageSize, signal).then((result) => setState({ status: "ready", items: result.items, total: result.total })).catch((error: unknown) => {
			if (!signal?.aborted) setState({ status: "error", error, items: [], total: 0 });
		});
	}, [host, page, pageSize]);
	useEffect(() => { const controller = new AbortController(); void load(controller.signal); return () => controller.abort(); }, [load, revision]);
	const totalPages = Math.max(1, Math.ceil(state.total / pageSize));
	const currentPage = Math.min(page, totalPages);
	useEffect(() => {
		if (state.status === "ready" && page > totalPages) setPage(totalPages);
	}, [page, state.status, totalPages]);
	async function confirmCancel() {
		if (!selected) return;
		setSubmitting(true); setFailure("");
		try { await cancelMaintenance(host, selected); setInspected(current => current?.windowID === selected.windowID ? undefined : current); setSelected(undefined); await load(); }
		catch (error) { setFailure(failureMessage(error, i18n, true)); }
		finally { setSubmitting(false); }
	}
	return <section className="pm-evidence-section">
		{state.status === "loading" && <ModuleState icon={<Activity />} text={i18n.t("loading")} />}
		{state.status === "error" && <ModuleState error icon={<AlertTriangle />} text={failureMessage(state.error, i18n)} action={<Button variant="outline" onClick={() => void load()}>{i18n.t("retry")}</Button>} />}
		{state.status === "ready" && state.items.length > 0 && <SignalList values={state.items} chart={items=><WindowChart items={items} i={i18n}/>} i18n={i18n} paginate={false} status={item => item.status}
      search={item => [item.owner, item.serviceName, item.alertName].join(" ")}
      label={status => maintenanceState(status as MaintenanceWindow["status"], i18n)}>
      {items => <div className="pm-table-wrap" data-praxis-records><table className="pm-table"><thead><tr><th>{i18n.t("owner")}</th><th>{i18n.t("maintenanceScope")}</th><th>{i18n.t("state")}</th><th>{i18n.t("silenceState")}</th><th>{i18n.t("startsAt")}</th><th>{i18n.t("endsAt")}</th><th className="pm-actions-col">{i18n.t("actions")}</th></tr></thead><tbody>{items.map((value) => {
        const actions: RowActionItem[] = [
          ...((value.status === "active" || value.status === "scheduled") ? [{ key: "cancel", label: i18n.t("cancelMaintenance"), variant: "danger" as const, onClick: () => { setFailure(""); setSelected(value); } }] : []),
        ];
        return <tr key={value.windowID} className="pm-clickable-row" onClick={() => setInspected((current) => (current && "windowID" in current && current.windowID === value.windowID ? undefined : value))}><td data-label={i18n.t("owner")}><strong>{value.owner}</strong></td><td data-label={i18n.t("maintenanceScope")}><code>{[value.serviceName, value.alertName].filter(Boolean).join(" · ") || i18n.t("ownerWide")}</code></td><td data-label={i18n.t("state")}><span className={value.status === "active" ? "pm-status pm-status-warning" : "pm-status"}>{maintenanceState(value.status, i18n)}</span></td><td data-label={i18n.t("silenceState")}><div><span>{silenceState(value.silenceState, i18n)}</span><small>{i18n.t("syncAttempts")} {i18n.number(value.syncAttempt, 0)}</small></div></td><td data-label={i18n.t("startsAt")}>{i18n.date(value.startsAt)}</td><td data-label={i18n.t("endsAt")}>{i18n.date(value.endsAt)}</td><td className="pm-actions-col" data-label={i18n.t("actions")}><RowActions moreLabel={i18n.t("moreActions")} actions={actions} /></td></tr>;
      })}</tbody></table></div>}</SignalList>}
		{state.status === "ready" && (state.total > 0 || page > 1) && <footer className="pm-pagination">
			<span>{i18n.t("pageSummary", { start: i18n.number(state.total === 0 ? 0 : (currentPage - 1) * pageSize + 1, 0), end: i18n.number(Math.min(currentPage * pageSize, state.total), 0), total: i18n.number(state.total, 0) })}</span>
			<div className="pm-pagination__controls">
				<label>
					<span>{i18n.t("rowsPerPage")}</span>
					<Select aria-label={i18n.t("rowsPerPage")} value={String(pageSize)} onChange={event => { setPageSize(Number(event.target.value)); setPage(1); }}>
						<SelectOption value="10">10</SelectOption>
						<SelectOption value="20">20</SelectOption>
						<SelectOption value="50">50</SelectOption>
						<SelectOption value="100">100</SelectOption>
					</Select>
				</label>
				<Button variant="outline" disabled={currentPage <= 1} onClick={() => setPage(value => Math.max(1, value - 1))}>{i18n.t("previousPage")}</Button>
				<span>{i18n.t("pageNumber", { page: currentPage, pages: totalPages })}</span>
				<Button variant="outline" disabled={currentPage >= totalPages} onClick={() => setPage(value => Math.min(totalPages, value + 1))}>{i18n.t("nextPage")}</Button>
			</div>
		</footer>}
		{state.status === "ready" && state.items.length === 0 && state.total === 0 && <Empty text={i18n.t("maintenanceEmpty")} />}
		<Drawer open={inspected !== undefined} onOpenChange={(open) => { if (!open) setInspected(undefined); }} title={i18n.t("maintenanceDetails")} collapseLabel={i18n.t("collapse")}>
			{inspected && <div className="pm-drawer-body">
				<h2>{inspected.owner}</h2>
				<dl>
					<div><dt>{i18n.t("maintenanceScope")}</dt><dd><code>{[inspected.serviceName, inspected.alertName].filter(Boolean).join(" · ") || i18n.t("ownerWide")}</code></dd></div>
					<div><dt>{i18n.t("state")}</dt><dd>{maintenanceState(inspected.status, i18n)}</dd></div>
					<div><dt>{i18n.t("silenceState")}</dt><dd>{silenceState(inspected.silenceState, i18n)} ({i18n.t("syncAttempts")} {i18n.number(inspected.syncAttempt, 0)})</dd></div>
					<div><dt>{i18n.t("startsAt")}</dt><dd>{i18n.date(inspected.startsAt)}</dd></div>
					<div><dt>{i18n.t("endsAt")}</dt><dd>{i18n.date(inspected.endsAt)}</dd></div>
				</dl>
				{(inspected.status === "active" || inspected.status === "scheduled") && <div className="pm-drawer-actions"><Button variant="danger" onClick={() => { setFailure(""); setSelected(inspected); }}>{i18n.t("cancelMaintenance")}</Button></div>}
			</div>}
		</Drawer>
		<Dialog open={selected !== undefined} onOpenChange={(open) => { if (!open && !submitting) setSelected(undefined); }} title={i18n.t("cancelMaintenanceTitle")} description={i18n.t("cancelMaintenanceHelp")} closeLabel={i18n.t("close")}><div className="pm-form">{selected && <p><strong>{selected.owner}</strong> · {i18n.date(selected.startsAt)} — {i18n.date(selected.endsAt)}</p>}{failure && <p className="pm-form-error" role="alert">{failure}</p>}<div className="pm-dialog-actions"><Button variant="ghost" disabled={submitting} onClick={() => setSelected(undefined)}>{i18n.t("close")}</Button><Button disabled={submitting} onClick={() => void confirmCancel()}>{submitting ? i18n.t("submitting") : i18n.t("cancelMaintenance")}</Button></div></div></Dialog>
	</section>;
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
  const serviceLabels: Record<string,string> = {
    praxis_console: "console", praxis_control: "control", "domainry-identity": "identity",
    praxis_llm_guard: "guard", praxis_llm_gateway: "llm_gateway", praxis_llm_usage: "usage", praxis_secret: "secret",
    "praxis-monitoring": wording(i18n,"监控服务","Monitoring","監視"), "praxis-plugins":wording(i18n,"插件管理","Plugins","プラグイン"), "praxis-git-broker":wording(i18n,"代码仓库","Repositories","リポジトリ"),
  };
  const services = [...new Set([...Object.keys(serviceLabels),
    ...overview.diagnosis.candidates.flatMap(x=>[x.traceQuery?.service,x.logQuery?.service].filter((v):v is string=>!!v))])];
  const now = new Date();

  const [traceID, setTraceID] = useState("");
  const [service, setService] = useState(services[0] ?? "praxis-monitoring");
  const [startsAt, setStartsAt] = useState(localDateTime(new Date(now.getTime() - 60 * 60 * 1000)));
  const [endsAt, setEndsAt] = useState(localDateTime(now));
  const [state, setState] = useState<{ status: "idle" | "loading" | "error"; kind?: ExpertLinkKind; error?: unknown }>({ status: "idle" });
  const allowed = host.hasCapability(monitoringCapabilities.expertLink);
  const validTrace = !traceID || traceIDPattern.test(traceID);
  const invalidTime = Boolean(startsAt && endsAt && endsAt <= startsAt);
  const canOpen = allowed && state.status !== "loading" && validTrace && !!startsAt && !!endsAt && !invalidTime;
  async function openQuery(kind: ExpertLinkKind) {
    if (!canOpen) return;
    setState({ status: "loading", kind });
    try {
      await openGrafana(() => readExpertLink(host, { kind, traceID, service, startsAt: new Date(startsAt), endsAt: new Date(endsAt) }));
      setState({ status: "idle" });
    } catch (error) {
      setState({ status: "error", error });
    }
  }
  function recent(minutes: number) {
    const end = new Date();
    setStartsAt(localDateTime(new Date(end.getTime() - minutes * 60_000)));
    setEndsAt(localDateTime(end));
    setState({ status: "idle" });
  }
  const [searchSeq, setSearchSeq] = useState(0);
  return <section className="pm-expert-entry">
    <div className="pm-trace-toolbar">
      <div className="pm-trace-toolbar-head">
        <SectionHeader icon={<ShieldCheck />} title={i18n.t("serverOwnedQuery")} description={i18n.t("serverOwnedQueryHelp")} />
        <div className="pm-expert-actions">
          <Button type="button" variant="outline" disabled={!canOpen} onClick={() => void openQuery("trace")}>{i18n.t(state.kind === "trace" ? "openingGrafana" : "traceView")}<ExternalLink /></Button>
          <Button type="button" variant="outline" disabled={!canOpen} onClick={() => void openQuery("logs")}>{i18n.t(state.kind === "logs" ? "openingGrafana" : "logView")}<ExternalLink /></Button>
        </div>
      </div>
      <form className="pm-expert-form" onSubmit={event => { event.preventDefault(); setSearchSeq((n) => n + 1); }}>
        <fieldset className="pm-trace-filter-grid" disabled={state.status === "loading"}>
          <label>{i18n.t("serviceLabel")}<Select value={service} onChange={(event) => { setService(event.target.value); setState({ status: "idle" }); }}>{services.map((value) => <SelectOption key={value} value={value}>{metricName(serviceLabels[value] ?? value, i18n)}</SelectOption>)}</Select></label>
          <label>{i18n.t("traceID")}<Input value={traceID} maxLength={32} autoComplete="off" spellCheck={false} aria-invalid={Boolean(traceID && !validTrace) || undefined} placeholder="输入 32 位 Trace ID（留空检索最近链路）" onChange={(event) => { setTraceID(event.target.value.toLowerCase().trim()); setState({ status: "idle" }); }} /></label>
          <label>{i18n.t("startsAt")}<Input type="datetime-local" value={startsAt} onChange={(event) => { setStartsAt(event.target.value); setState({ status: "idle" }); }} /></label>
          <label>{i18n.t("endsAt")}<Input type="datetime-local" aria-invalid={invalidTime || undefined} value={endsAt} onChange={(event) => { setEndsAt(event.target.value); setState({ status: "idle" }); }} /></label>
        </fieldset>
        <div className="pm-trace-toolbar-foot">
          <div className="pm-duration">
            {wording(i18n,"最近","Last","直近")}
            {[15, 60, 360].map(minutes => <Button type="button" key={minutes} variant="outline" onClick={() => recent(minutes)}>{formatDuration(minutes * 60, i18n)}</Button>)}
          </div>
          <Button type="submit" disabled={!allowed || Boolean(traceID && !validTrace) || invalidTime}>
            <RefreshCw size={14} /> 检索最近链路
          </Button>
        </div>
        {traceID && !validTrace && <p className="pm-form-error">{i18n.t("invalidTrace")}</p>}
        {invalidTime && <p className="pm-form-error" role="alert">{i18n.t("invalidTime")}</p>}
        {!allowed && <p className="pm-form-error">{i18n.t("noAccess")}</p>}
        {state.status === "error" && <p className="pm-form-error">{failureMessage(state.error, i18n)}</p>}
      </form>
    </div>
    <TraceTreeViewer host={host} service={service} traceID={traceID} startsAt={startsAt} endsAt={endsAt} allowed={allowed} triggerSeq={searchSeq} />
  </section>;
}

function localDateTime(value: Date): string {
  const offset = value.getTimezoneOffset() * 60_000;
  return new Date(value.getTime() - offset).toISOString().slice(0, 16);
}

function MaintenanceDialog({ source, host, overview, open, onOpenChange, onComplete }: { source?: ActiveAlert; host: PraxisMonitoringHost; overview: Overview; open: boolean; onOpenChange(value: boolean): void; onComplete(): void }) {
  const i18n = createI18n(host.locale); const owners = serviceOwners(overview);
  const [owner, setOwner] = useState(source?.owner ?? "");
  const [service, setService] = useState(source?.service ?? "");
  const [alert, setAlert] = useState(source?.alertName ?? "");
  const [reason, setReason] = useState(""); const [start, setStart] = useState(""); const [end, setEnd] = useState(""); const [submitting, setSubmitting] = useState(false); const [failure, setFailure] = useState("");
  const matching = overview.alerts.items.filter(item => item.owner === owner);
  const serviceOptions = [...new Set(matching.map(item => item.service).filter((name): name is string => !!name))];
  const alertOptions = [...new Set(matching.filter(item => !service || item.service === service).map(item => item.alertName))];
  const invalidTime = !!start && !!end && end <= start;
  function setDuration(minutes: number) {
    const from = start ? new Date(start) : new Date(Date.now() + 5 * 60_000);
    if (!start) setStart(localDateTime(from));
    setEnd(localDateTime(new Date(from.getTime() + minutes * 60_000)));
  }
  async function submit() { setSubmitting(true); setFailure(""); try { await createMaintenance(host, { owner, serviceName: service, alertName: alert, reason, startsAt: new Date(start), endsAt: new Date(end) }); onComplete(); } catch (error) { setFailure(failureMessage(error, i18n, true, "invalidScope")); } finally { setSubmitting(false); } }
  return <Dialog open={open} onOpenChange={next => { if (!submitting) onOpenChange(next); }} title={i18n.t("maintenanceTitle")} description={i18n.t("maintenanceHelp")} closeLabel={i18n.t("close")}><div className="pm-form pm-form-grid"><label>{i18n.t("owner")}<Select value={owner} onChange={event => { setOwner(event.target.value); setService(""); setAlert(""); }}><SelectOption value="">{i18n.t("chooseService")}</SelectOption>{owners.map(value => <SelectOption key={value} value={value}>{metricName(value, i18n)}</SelectOption>)}</Select></label><label>{i18n.t("serviceName")}<praxis-choice config={{ label: i18n.t("serviceName"), value: service, disabled: !owner, custom: true, parent: owner,
      options: serviceOptions.map(value => ({ value, label: value })), onPick: value => { setService(value); setAlert(""); } }} /></label><label>{i18n.t("alertName")}<praxis-choice config={{ label: i18n.t("alertName"), value: alert, disabled: !owner, custom: true, parent: owner + "/" + service,
      options: alertOptions.map(value => ({ value, label: value })), onPick: setAlert }} /></label><label>{i18n.t("startsAt")}<Input type="datetime-local" value={start} onChange={(event) => setStart(event.target.value)} /></label><label>{i18n.t("endsAt")}<Input type="datetime-local" aria-invalid={invalidTime || undefined} value={end} onChange={(event) => setEnd(event.target.value)} /></label>{invalidTime && <p className="pm-form-error pm-form-wide" role="alert">{i18n.t("invalidTime")}</p>}<div className="pm-form-wide pm-duration"><span className="praxis-title">{i18n.t("durationLabel")}<praxis-tip label={i18n.t("durationLabel")} text={i18n.t("startsSoon")} /></span>{[30, 60, 120].map(minutes => <Button key={minutes} variant="outline" onClick={() => setDuration(minutes)}>{formatDuration(minutes * 60, i18n)}</Button>)}</div><label className="pm-form-wide">{i18n.t("reason")}<Textarea value={reason} maxLength={512} rows={4} onChange={(event) => setReason(event.target.value)} /></label>{failure && <p className="pm-form-error pm-form-wide" role="alert">{failure}</p>}<div className="pm-dialog-actions pm-form-wide"><Button variant="ghost" disabled={submitting} onClick={() => onOpenChange(false)}>{i18n.t("cancel")}</Button><Button disabled={submitting || !owner || !reason.trim() || !start || !end || invalidTime} onClick={() => void submit()}>{submitting ? i18n.t("submitting") : i18n.t("create")}</Button></div></div></Dialog>;
}

function SectionHeader({ icon, title, description }: { icon: ReactNode; title: string; description?: string }) { return <header className="pm-section-header"><span>{icon}</span><div><h2 className={description ? "praxis-title" : undefined}>{title}{description && <praxis-tip label={title} text={description} />}</h2></div></header>; }
function Fact({ label, value }: { label: string; value: number }) { return <div><span>{label}</span><strong>{value}</strong></div>; }
function Empty({ text }: { text: string }) { return <div className="pm-empty"><CircleHelp /><span>{text}</span></div>; }
function ModuleState({ icon, text, title, action, error = false }: { icon: ReactNode; title?: string; text: string; action?: ReactNode; error?: boolean }) { return <div role={error ? "alert" : "status"} className={`pm-module-state${error ? " is-error" : ""}`}>{icon}{title && <strong>{title}</strong>}<span>{text}</span>{action}</div>; }
function Status({ severity, value, i18n }: { i18n: ReturnType<typeof createI18n>; severity: string; value: string }) { return <span className={`pm-status pm-status-${severity}`}>{signalLabel(value, i18n)}</span>; }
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
function diagnosisCopy(value: DiagnosisCandidate, i18n: ReturnType<typeof createI18n>) {
  const guide = diagnosisGuide(value, i18n);
  return {
    ...guide,
    cause: guide.cause ?? i18n.t(diagnosisCauseKeys[value.reasonCode] ?? "diagnosisUnknownCause"),
    impact: guide.impact ?? i18n.t(diagnosisImpactKeys[value.businessImpactCode] ?? "diagnosisUnknownImpact"),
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
  if(i18n.locale==="zh-CN"&&planImpact(value))return planImpact(value)!;
  return i18n.t(alertImpactKeys[value.businessImpact ?? ""] ?? "alertImpactUnknown");
}
