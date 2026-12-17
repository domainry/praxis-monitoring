import { useCallback, useEffect, useState } from "react";
import { ChevronDown, ChevronRight, AlertTriangle, FileText, GitBranch, Copy, Check, X, Tag, Clock } from "lucide-react";
import { monitoringAudience, type PraxisMonitoringHost } from "./contracts";
import { Button } from "./components/ui";

interface TraceSummary {
  trace_id: string;
  root_service: string;
  root_operation: string;
  start_ms: number;
  duration_ms: number;
}

interface TraceSpanNode {
  span_id: string;
  parent_span_id?: string;
  service: string;
  operation: string;
  kind?: string;
  start_offset_ms: number;
  duration_ms: number;
  status: string;
  attributes?: Record<string, string>;
  children?: TraceSpanNode[];
}

interface TraceLogEntry {
  timestamp_ms: number;
  service: string;
  level?: string;
  line: string;
}

interface TraceDetail {
  trace_id: string;
  total_duration_ms: number;
  span_count: number;
  error_count: number;
  roots: TraceSpanNode[];
  logs: TraceLogEntry[];
}

function collectAllSpanIds(nodes: TraceSpanNode[], out: Set<string>) {
  for (const n of nodes) {
    if (n.children && n.children.length > 0) {
      out.add(n.span_id);
      collectAllSpanIds(n.children, out);
    }
  }
}

function collectServiceCounts(nodes: TraceSpanNode[], counts: Map<string, number>) {
  for (const n of nodes) {
    counts.set(n.service, (counts.get(n.service) ?? 0) + 1);
    if (n.children && n.children.length > 0) {
      collectServiceCounts(n.children, counts);
    }
  }
}

function countSubtreeSpans(node: TraceSpanNode): number {
  let total = 0;
  for (const child of node.children ?? []) {
    total += 1 + countSubtreeSpans(child);
  }
  return total;
}

function findSpanById(nodes: TraceSpanNode[], id: string): TraceSpanNode | null {
  for (const n of nodes) {
    if (n.span_id === id) return n;
    if (n.children && n.children.length > 0) {
      const found = findSpanById(n.children, id);
      if (found) return found;
    }
  }
  return null;
}

const servicePalette = ["#2563eb", "#0891b2", "#7c3aed", "#059669", "#d97706", "#db2777"];
function serviceColor(name: string): string {
  let hash = 0;
  for (let i = 0; i < name.length; i += 1) hash = (hash * 31 + name.charCodeAt(i)) >>> 0;
  return servicePalette[hash % servicePalette.length]!;
}

function parseStructuredLog(raw: string): { level?: string; msg: string; errorCode?: string; extras: Array<[string, string]> } {
  try {
    const obj = JSON.parse(raw) as Record<string, unknown>;
    if (obj && typeof obj === "object" && !Array.isArray(obj)) {
      const level = typeof obj.level === "string" ? obj.level.toUpperCase() : undefined;
      const msg = typeof obj.msg === "string" ? obj.msg : (typeof obj.message === "string" ? obj.message : "");
      const errorCode = typeof obj.error_code === "string" && obj.error_code ? obj.error_code : undefined;
      const skip = new Set(["level", "msg", "message", "error_code", "service", "timestamp", "trace_id"]);
      const extras: Array<[string, string]> = [];
      for (const [k, v] of Object.entries(obj)) {
        if (!skip.has(k) && v !== "" && v !== null && v !== undefined) {
          extras.push([k, String(v)]);
        }
      }
      return { level, msg: msg || raw, errorCode, extras };
    }
  } catch {
    // Plain text fallback
  }
  return { msg: raw, extras: [] };
}

export function TraceTreeViewer({
  host,
  service,
  traceID,
  startsAt,
  endsAt,
  allowed,
  triggerSeq = 0,
}: {
  host: PraxisMonitoringHost;
  service: string;
  traceID: string;
  startsAt: string;
  endsAt: string;
  allowed: boolean;
  triggerSeq?: number;
}) {
  const [traces, setTraces] = useState<TraceSummary[]>([]);
  const [loadingList, setLoadingList] = useState(false);
  const [listError, setListError] = useState("");
  const [selectedId, setSelectedId] = useState<string>("");
  const [detail, setDetail] = useState<TraceDetail | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [detailError, setDetailError] = useState("");
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [inspectedSpanId, setInspectedSpanId] = useState<string>("");
  const [copiedId, setCopiedId] = useState(false);

  const loadDetail = useCallback(async (id: string) => {
    setSelectedId(id);
    setLoadingDetail(true);
    setDetailError("");
    setInspectedSpanId("");
    try {
      const resp = await host.request({
        audience: monitoringAudience,
        path: `/api/monitoring-management/v1/traces/detail?trace_id=${encodeURIComponent(id)}`,
        init: { method: "GET", headers: { Accept: "application/json" } },
      });
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
      const data = (await resp.json()) as TraceDetail;
      setDetail(data);
      const all = new Set<string>();
      collectAllSpanIds(data.roots ?? [], all);
      setExpanded(all);
    } catch {
      setDetail(null);
      setDetailError("无法加载该 Trace 的调用树与关联日志，请稍后重试。");
    } finally {
      setLoadingDetail(false);
    }
  }, [host]);

  const searchTraces = useCallback(async () => {
    if (!allowed) return;
    setLoadingList(true);
    setListError("");
    try {
      const params = new URLSearchParams();
      params.set("limit", "20");
      if (traceID.trim()) {
        params.set("trace_id", traceID.trim());
      } else if (service && service !== "all") {
        params.set("service", service);
      }
      if (startsAt) {
        const ms = Date.parse(startsAt);
        if (!Number.isNaN(ms)) params.set("from_ms", String(ms));
      }
      if (endsAt) {
        const ms = Date.parse(endsAt);
        if (!Number.isNaN(ms)) params.set("to_ms", String(ms));
      }
      const resp = await host.request({
        audience: monitoringAudience,
        path: `/api/monitoring-management/v1/traces/search?${params.toString()}`,
        init: { method: "GET", headers: { Accept: "application/json" } },
      });
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
      const data = (await resp.json()) as { traces?: TraceSummary[] };
      const list = data.traces ?? [];
      setTraces(list);
      if (list.length > 0) {
        const nextId = list.some((item) => item.trace_id === selectedId) ? selectedId : list[0]!.trace_id;
        void loadDetail(nextId);
      } else {
        setDetail(null);
        setSelectedId("");
      }
    } catch {
      setListError("无法从 Tempo 检索链路列表，请检查观测管线状态。");
    } finally {
      setLoadingList(false);
    }
  }, [allowed, endsAt, host, loadDetail, selectedId, service, startsAt, traceID]);

  useEffect(() => {
    if (allowed) void searchTraces();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [allowed, triggerSeq]);

  if (!allowed) return null;

  const toggleNode = (spanId: string) => {
    setExpanded((cur) => {
      const next = new Set(cur);
      if (next.has(spanId)) next.delete(spanId);
      else next.add(spanId);
      return next;
    });
  };

  const expandAll = () => {
    if (!detail) return;
    const all = new Set<string>();
    collectAllSpanIds(detail.roots ?? [], all);
    setExpanded(all);
  };

  const collapseAll = () => setExpanded(new Set());

  const copyTraceId = () => {
    if (!detail) return;
    void navigator.clipboard?.writeText(detail.trace_id);
    setCopiedId(true);
    setTimeout(() => setCopiedId(false), 1500);
  };

  const totalMs = Math.max(detail?.total_duration_ms ?? 1, 0.001);
  const inspectedNode = detail && inspectedSpanId ? findSpanById(detail.roots ?? [], inspectedSpanId) : null;
  const inspectorOpen = Boolean(inspectedNode);

  const renderSpanNode = (node: TraceSpanNode, depth: number) => {
    const hasChildren = Boolean(node.children && node.children.length > 0);
    const isExpanded = expanded.has(node.span_id);
    const isInspected = inspectedSpanId === node.span_id;
    const leftPct = Math.min(100, Math.max(0, (node.start_offset_ms / totalMs) * 100));
    const widthPct = Math.min(100 - leftPct, Math.max(1.8, (node.duration_ms / totalMs) * 100));
    const isErr = node.status === "error";
    const barColor = isErr ? "#dc2626" : serviceColor(node.service);

    return (
      <div key={node.span_id}>
        <div
          style={{
            display: "grid",
            gridTemplateColumns: inspectorOpen ? "minmax(180px, 1.4fr) minmax(100px, 1fr) 68px" : "minmax(260px, 1.65fr) minmax(160px, 1fr) 76px",
            alignItems: "center",
            gap: "10px",
            padding: "8px 12px",
            borderBottom: "1px solid #f1f5f9",
            borderLeft: isInspected ? `3px solid ${barColor}` : "3px solid transparent",
            background: isInspected ? "#eff6ff" : isErr ? "#fef2f2" : "#fff",
            cursor: "pointer",
            fontSize: "12.5px",
            transition: "background 120ms ease",
          }}
          onClick={() => setInspectedSpanId(isInspected ? "" : node.span_id)}
        >
          <div style={{ display: "flex", alignItems: "center", gap: "6px", paddingLeft: `${depth * 18}px`, minWidth: 0 }}>
            {hasChildren ? (
              <button
                type="button"
                aria-label={isExpanded ? "折叠子调用" : "展开子调用"}
                onClick={(e) => { e.stopPropagation(); toggleNode(node.span_id); }}
                style={{ border: 0, background: "transparent", padding: "2px", cursor: "pointer", display: "inline-flex", color: "#475569", flexShrink: 0 }}
              >
                {isExpanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
              </button>
            ) : (
              <span style={{ width: "18px", height: "16px", display: "inline-flex", alignItems: "center", justifyContent: "center", flexShrink: 0 }}>
                {depth > 0 && <span style={{ width: "6px", height: "6px", borderRadius: "50%", background: `${barColor}66` }} />}
              </span>
            )}
            <span
              style={{
                fontSize: "11px",
                fontWeight: 600,
                padding: "1px 6px",
                borderRadius: "4px",
                background: `${barColor}15`,
                color: barColor,
                whiteSpace: "nowrap",
                flexShrink: 0,
              }}
            >
              {node.service}
            </span>
            <span
              style={{ fontWeight: isInspected ? 600 : 500, color: isErr ? "#991b1b" : "#0f172a", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}
              title={node.operation}
            >
              {node.operation}
            </span>
            {hasChildren && (
              <span style={{ fontSize: "10.5px", fontWeight: 600, padding: "0 5px", borderRadius: "999px", background: "#f1f5f9", color: "#64748b", flexShrink: 0 }}>
                {countSubtreeSpans(node)}
              </span>
            )}
            {isErr && <AlertTriangle size={13} color="#dc2626" style={{ flexShrink: 0 }} aria-label="错误" />}
          </div>

          <div style={{ position: "relative", height: "16px", background: "#f8fafc", borderRadius: "4px", overflow: "hidden", border: "1px solid #f1f5f9" }}>
            {[25, 50, 75].map((pct) => (
              <span key={pct} style={{ position: "absolute", left: `${pct}%`, top: 0, bottom: 0, width: "1px", background: "#e2e8f0" }} />
            ))}
            <div
              style={{
                position: "absolute",
                left: `${leftPct}%`,
                width: `${widthPct}%`,
                top: "2px",
                bottom: "2px",
                background: barColor,
                borderRadius: "3px",
              }}
              title={`+${node.start_offset_ms.toFixed(1)}ms · 耗时 ${node.duration_ms.toFixed(2)}ms`}
            />
          </div>

          <div style={{ textAlign: "right", fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace", fontSize: "11.5px", fontWeight: isErr ? 600 : 500, color: isErr ? "#dc2626" : "#334155" }}>
            {node.duration_ms.toFixed(1)} ms
          </div>
        </div>
        {hasChildren && isExpanded && node.children!.map((child) => renderSpanNode(child, depth + 1))}
      </div>
    );
  };

  return (
    <section style={{ width: "100%", display: "grid", gap: "12px" }}>
      {listError && <p className="pm-form-error" role="alert">{listError}</p>}

      <div style={{ display: "grid", gridTemplateColumns: inspectorOpen ? "210px minmax(0, 1fr)" : "minmax(230px, 270px) minmax(0, 1fr)", gap: "12px", alignItems: "start", width: "100%" }}>
        {/* Left: Compact Trace List */}
        <div style={{ border: "1px solid #e2e8f0", borderRadius: "10px", background: "#fff", overflow: "hidden" }}>
          <div style={{ padding: "10px 12px", borderBottom: "1px solid #e2e8f0", fontWeight: 600, fontSize: "13px", background: "#f8fafc", display: "flex", alignItems: "center", justifyContent: "space-between" }}>
            <span style={{ display: "inline-flex", alignItems: "center", gap: "6px" }}>
              <GitBranch size={14} color="#475569" /> 最近链路
            </span>
            <span style={{ fontSize: "11.5px", fontWeight: 500, padding: "1px 7px", borderRadius: "999px", background: "#e2e8f0", color: "#334155" }}>
              {traces.length}
            </span>
          </div>
          <div style={{ maxHeight: "560px", overflowY: "auto" }}>
            {traces.length === 0 ? (
              <div style={{ padding: "28px 14px", textAlign: "center", color: "#64748b", fontSize: "13px" }}>
                {loadingList ? "正在检索链路…" : "当前时间范围内暂无链路记录"}
              </div>
            ) : (
              traces.map((tr) => {
                const active = tr.trace_id === selectedId;
                const slow = tr.duration_ms > 250;
                return (
                  <button
                    key={tr.trace_id}
                    type="button"
                    onClick={() => void loadDetail(tr.trace_id)}
                    style={{
                      width: "100%",
                      textAlign: "left",
                      border: 0,
                      borderLeft: active ? "3px solid #2563eb" : "3px solid transparent",
                      borderBottom: "1px solid #f1f5f9",
                      padding: "10px 10px",
                      background: active ? "#eff6ff" : "#fff",
                      cursor: "pointer",
                      display: "grid",
                      gap: "4px",
                    }}
                  >
                    <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: "6px" }}>
                      <strong style={{ fontSize: "12.5px", color: "#0f172a", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                        {tr.root_operation || tr.trace_id}
                      </strong>
                      <span
                        style={{
                          fontSize: "11px",
                          fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace",
                          fontWeight: 600,
                          padding: "1px 5px",
                          borderRadius: "4px",
                          background: slow ? "#fef3c7" : "#f1f5f9",
                          color: slow ? "#b45309" : "#475569",
                          whiteSpace: "nowrap",
                        }}
                      >
                        {tr.duration_ms} ms
                      </span>
                    </div>
                    <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", fontSize: "11px", color: "#64748b" }}>
                      <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{tr.root_service || "unknown"}</span>
                      <code style={{ fontSize: "10.5px", color: "#94a3b8" }}>{tr.trace_id.slice(0, 8)}…</code>
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </div>

        {/* Main Panel: Waterfall + Right-Side Span Detail & Correlated Logs Drawer */}
        <div style={{ border: "1px solid #e2e8f0", borderRadius: "10px", background: "#fff", overflow: "hidden", minWidth: 0 }}>
          {/* Trace Summary Header */}
          <div style={{ padding: "10px 14px", borderBottom: "1px solid #e2e8f0", background: "#f8fafc", display: "flex", justifyContent: "space-between", alignItems: "center", flexWrap: "wrap", gap: "8px" }}>
            <div style={{ display: "flex", alignItems: "center", flexWrap: "wrap", gap: "8px", fontSize: "13px" }}>
              {detail ? (
                <>
                  <strong>Trace</strong>
                  <code style={{ background: "#fff", border: "1px solid #e2e8f0", borderRadius: "4px", padding: "1px 6px", fontSize: "12px" }}>{detail.trace_id}</code>
                  <button
                    type="button"
                    onClick={copyTraceId}
                    title="复制 Trace ID"
                    style={{ border: 0, background: "transparent", cursor: "pointer", padding: "2px", display: "inline-flex", color: "#64748b" }}
                  >
                    {copiedId ? <Check size={14} color="#059669" /> : <Copy size={14} />}
                  </button>
                  <span style={{ color: "#cbd5e1" }}>|</span>
                  <span>总耗时 <strong>{detail.total_duration_ms.toFixed(1)} ms</strong></span>
                  <span style={{ padding: "1px 7px", borderRadius: "999px", background: "#e2e8f0", color: "#334155", fontSize: "11.5px", fontWeight: 600 }}>
                    {detail.span_count} Spans
                  </span>
                  {detail.error_count > 0 && (
                    <span style={{ padding: "1px 7px", borderRadius: "999px", background: "#fee2e2", color: "#b91c1c", fontSize: "11.5px", fontWeight: 600 }}>
                      异常 {detail.error_count}
                    </span>
                  )}
                </>
              ) : (
                <strong>树形调用链详情</strong>
              )}
            </div>
            {detail && (
              <div style={{ display: "flex", gap: "6px" }}>
                <Button type="button" variant="outline" onClick={expandAll}>全部展开</Button>
                <Button type="button" variant="outline" onClick={collapseAll}>全部折叠</Button>
              </div>
            )}
          </div>

          {detailError && <p className="pm-form-error" style={{ margin: "12px" }} role="alert">{detailError}</p>}
          {loadingDetail && <div style={{ padding: "28px", textAlign: "center", color: "#64748b", fontSize: "13px" }}>正在构建树形调用链与关联日志…</div>}

          {!loadingDetail && detail && (
            <>
              {/* Service Breakdown Strip */}
              {(() => {
                const svcCounts = new Map<string, number>();
                collectServiceCounts(detail.roots ?? [], svcCounts);
                return (
                  <div style={{ display: "flex", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: "8px", padding: "8px 14px", borderBottom: "1px solid #f1f5f9", background: "#fff" }}>
                    <div style={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: "8px" }}>
                      <span style={{ fontSize: "11.5px", color: "#64748b", fontWeight: 600 }}>涉及服务</span>
                      {Array.from(svcCounts.entries()).map(([svcName, count]) => {
                        const c = serviceColor(svcName);
                        return (
                          <span key={svcName} style={{ display: "inline-flex", alignItems: "center", gap: "6px", padding: "2px 8px", borderRadius: "999px", background: "#f8fafc", border: "1px solid #e2e8f0", fontSize: "11.5px", color: "#0f172a" }}>
                            <span style={{ width: "8px", height: "8px", borderRadius: "50%", background: c }} />
                            <span>{svcName}</span>
                            <strong style={{ color: "#64748b" }}>{count}</strong>
                          </span>
                        );
                      })}
                    </div>
                    {!inspectorOpen && (
                      <span style={{ fontSize: "11.5px", color: "#64748b" }}>点击任意 Span 行在右侧查看属性与关联日志</span>
                    )}
                  </div>
                );
              })()}

              {/* Split Body: Left Waterfall + Right Inspector Drawer */}
              <div style={{ display: "grid", gridTemplateColumns: inspectorOpen ? "minmax(0, 1fr) 360px" : "minmax(0, 1fr)", alignItems: "stretch", minHeight: "400px" }}>
                {/* Waterfall Column */}
                <div style={{ minWidth: 0, borderRight: inspectorOpen ? "1px solid #e2e8f0" : "none" }}>
                  <div
                    style={{
                      display: "grid",
                      gridTemplateColumns: inspectorOpen ? "minmax(180px, 1.4fr) minmax(100px, 1fr) 68px" : "minmax(260px, 1.65fr) minmax(160px, 1fr) 76px",
                      gap: "10px",
                      padding: "6px 12px 6px 15px",
                      borderBottom: "1px solid #e2e8f0",
                      background: "#f8fafc",
                      fontSize: "11px",
                      color: "#64748b",
                      fontWeight: 600,
                    }}
                  >
                    <span>Service &amp; Operation</span>
                    <div style={{ display: "flex", justifyContent: "space-between", fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace" }}>
                      <span>0</span>
                      <span>{(totalMs * 0.5).toFixed(0)}ms</span>
                      <span>{totalMs.toFixed(0)}ms</span>
                    </div>
                    <span style={{ textAlign: "right" }}>耗时</span>
                  </div>
                  <div style={{ maxHeight: "480px", overflowY: "auto" }}>
                    {(detail.roots ?? []).map((root) => renderSpanNode(root, 0))}
                  </div>
                </div>

                {/* Right-Side Span Detail & Correlated Logs Panel */}
                {inspectedNode && (() => {
                  const isErr = inspectedNode.status === "error";
                  const accent = isErr ? "#dc2626" : serviceColor(inspectedNode.service);
                  return (
                    <aside
                      aria-label="Span 详情"
                      style={{
                        background: "#f8fafc",
                        display: "flex",
                        flexDirection: "column",
                        maxHeight: "516px",
                        overflowY: "auto",
                      }}
                    >
                      {/* Inspector Header */}
                      <div style={{ padding: "12px 14px", background: "#fff", borderBottom: "1px solid #e2e8f0", borderTop: `3px solid ${accent}` }}>
                        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: "8px" }}>
                          <div style={{ minWidth: 0 }}>
                            <div style={{ display: "flex", alignItems: "center", gap: "6px", marginBottom: "4px" }}>
                              <span style={{ fontSize: "11px", fontWeight: 600, padding: "1px 6px", borderRadius: "4px", background: `${accent}18`, color: accent }}>
                                {inspectedNode.service}
                              </span>
                              <span style={{ fontSize: "11px", fontWeight: 600, padding: "1px 6px", borderRadius: "4px", background: isErr ? "#fee2e2" : "#dcfce7", color: isErr ? "#b91c1c" : "#15803d" }}>
                                {inspectedNode.status}
                              </span>
                            </div>
                            <h4 style={{ margin: 0, fontSize: "13.5px", fontWeight: 600, color: "#0f172a", wordBreak: "break-word" }}>
                              {inspectedNode.operation}
                            </h4>
                          </div>
                          <button
                            type="button"
                            aria-label="关闭详情"
                            onClick={() => setInspectedSpanId("")}
                            style={{ border: 0, background: "transparent", cursor: "pointer", padding: "2px", color: "#64748b", flexShrink: 0 }}
                          >
                            <X size={16} />
                          </button>
                        </div>
                      </div>

                      {/* Timing & IDs */}
                      <div style={{ padding: "12px 14px", borderBottom: "1px solid #e2e8f0", display: "grid", gap: "8px" }}>
                        <div style={{ display: "flex", alignItems: "center", gap: "6px", fontSize: "12px", fontWeight: 600, color: "#334155" }}>
                          <Clock size={13} color="#64748b" /> 耗时与标识
                        </div>
                        <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: "8px", fontSize: "12px" }}>
                          <div style={{ background: "#fff", border: "1px solid #e2e8f0", borderRadius: "6px", padding: "6px 8px" }}>
                            <div style={{ fontSize: "11px", color: "#64748b" }}>耗时</div>
                            <strong style={{ fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace", color: isErr ? "#dc2626" : "#0f172a" }}>
                              {inspectedNode.duration_ms.toFixed(2)} ms
                            </strong>
                          </div>
                          <div style={{ background: "#fff", border: "1px solid #e2e8f0", borderRadius: "6px", padding: "6px 8px" }}>
                            <div style={{ fontSize: "11px", color: "#64748b" }}>起始偏移</div>
                            <strong style={{ fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace", color: "#0f172a" }}>
                              +{inspectedNode.start_offset_ms.toFixed(2)} ms
                            </strong>
                          </div>
                        </div>
                        <div style={{ background: "#fff", border: "1px solid #e2e8f0", borderRadius: "6px", padding: "6px 8px", fontSize: "11.5px", display: "grid", gap: "4px", fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace" }}>
                          <div style={{ display: "flex", justifyContent: "space-between", gap: "8px" }}>
                            <span style={{ color: "#64748b" }}>Span ID</span>
                            <span style={{ color: "#0f172a" }}>{inspectedNode.span_id}</span>
                          </div>
                          {inspectedNode.parent_span_id && (
                            <div style={{ display: "flex", justifyContent: "space-between", gap: "8px" }}>
                              <span style={{ color: "#64748b" }}>Parent ID</span>
                              <span style={{ color: "#0f172a" }}>{inspectedNode.parent_span_id}</span>
                            </div>
                          )}
                        </div>
                      </div>

                      {/* Attributes Key-Value Table */}
                      <div style={{ padding: "12px 14px", borderBottom: "1px solid #e2e8f0", display: "grid", gap: "8px" }}>
                        <div style={{ display: "flex", alignItems: "center", gap: "6px", fontSize: "12px", fontWeight: 600, color: "#334155" }}>
                          <Tag size={13} color="#64748b" /> Span 属性（Attributes）
                        </div>
                        {inspectedNode.attributes && Object.keys(inspectedNode.attributes).length > 0 ? (
                          <div style={{ background: "#fff", border: "1px solid #e2e8f0", borderRadius: "6px", overflow: "hidden" }}>
                            {Object.entries(inspectedNode.attributes).map(([k, v], idx) => {
                              const isErrAttr = k === "status.message" || (k.includes("status_code") && Number(v) >= 500);
                              return (
                                <div
                                  key={k}
                                  style={{
                                    display: "grid",
                                    gridTemplateColumns: "minmax(110px, 0.9fr) minmax(0, 1.1fr)",
                                    gap: "8px",
                                    padding: "6px 8px",
                                    borderTop: idx > 0 ? "1px solid #f1f5f9" : "none",
                                    background: isErrAttr ? "#fef2f2" : "#fff",
                                    fontSize: "11.5px",
                                    fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace",
                                  }}
                                >
                                  <span style={{ color: "#64748b", overflowWrap: "anywhere" }}>{k}</span>
                                  <span style={{ color: isErrAttr ? "#b91c1c" : "#0f172a", fontWeight: isErrAttr ? 600 : 500, overflowWrap: "anywhere" }}>{v}</span>
                                </div>
                              );
                            })}
                          </div>
                        ) : (
                          <div style={{ fontSize: "12px", color: "#94a3b8" }}>无额外安全属性标签</div>
                        )}
                      </div>

                      {/* Correlated Loki Logs inside Right Panel */}
                      <div style={{ padding: "12px 14px", display: "grid", gap: "8px" }}>
                        <div style={{ display: "flex", alignItems: "center", gap: "6px", fontSize: "12px", fontWeight: 600, color: "#334155" }}>
                          <FileText size={13} color="#64748b" /> 关联日志（Loki · {detail.logs?.length ?? 0} 条）
                        </div>
                        {!detail.logs || detail.logs.length === 0 ? (
                          <div style={{ fontSize: "12px", color: "#94a3b8" }}>该 Trace 暂无匹配的 Loki 日志。</div>
                        ) : (
                          <div style={{ display: "grid", gap: "6px" }}>
                            {detail.logs.map((log, idx) => {
                              const parsed = parseStructuredLog(log.line);
                              const lvl = (parsed.level || log.level || "INFO").toUpperCase();
                              const isErrLog = lvl === "ERROR" || lvl === "FATAL";
                              const isWarnLog = lvl === "WARN" || lvl === "WARNING";
                              return (
                                <div
                                  key={idx}
                                  style={{
                                    background: "#fff",
                                    border: `1px solid ${isErrLog ? "#fecaca" : "#e2e8f0"}`,
                                    borderLeft: `3px solid ${isErrLog ? "#dc2626" : isWarnLog ? "#d97706" : "#2563eb"}`,
                                    borderRadius: "6px",
                                    padding: "8px 10px",
                                    display: "grid",
                                    gap: "4px",
                                    fontSize: "11.5px",
                                  }}
                                >
                                  <div style={{ display: "flex", alignItems: "center", flexWrap: "wrap", gap: "5px" }}>
                                    <span style={{ fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace", fontSize: "10.5px", color: "#64748b" }}>
                                      {new Date(log.timestamp_ms).toLocaleTimeString()}
                                    </span>
                                    <span
                                      style={{
                                        fontSize: "10px",
                                        fontWeight: 700,
                                        padding: "1px 5px",
                                        borderRadius: "4px",
                                        background: isErrLog ? "#fee2e2" : isWarnLog ? "#fef3c7" : "#dbeafe",
                                        color: isErrLog ? "#b91c1c" : isWarnLog ? "#b45309" : "#1d4ed8",
                                      }}
                                    >
                                      {lvl}
                                    </span>
                                    {parsed.errorCode && (
                                      <code style={{ fontSize: "10.5px", padding: "1px 5px", borderRadius: "4px", background: "#fef2f2", color: "#b91c1c" }}>
                                        {parsed.errorCode}
                                      </code>
                                    )}
                                  </div>
                                  <div style={{ color: "#0f172a", lineHeight: 1.45, wordBreak: "break-word" }}>{parsed.msg}</div>
                                  {parsed.extras.length > 0 && (
                                    <div style={{ display: "flex", flexWrap: "wrap", gap: "4px", marginTop: "2px" }}>
                                      {parsed.extras.map(([k, v]) => (
                                        <span key={k} style={{ fontSize: "10.5px", fontFamily: "ui-monospace, SFMono-Regular, Menlo, monospace", color: "#475569", background: "#f1f5f9", padding: "1px 5px", borderRadius: "4px" }}>
                                          {k}={v}
                                        </span>
                                      ))}
                                    </div>
                                  )}
                                </div>
                              );
                            })}
                          </div>
                        )}
                      </div>
                    </aside>
                  );
                })()}
              </div>
            </>
          )}
        </div>
      </div>
    </section>
  );
}
