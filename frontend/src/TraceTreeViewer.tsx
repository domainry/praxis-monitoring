import { useCallback, useEffect, useState } from "react";
import { ChevronDown, ChevronRight, RefreshCw, AlertTriangle, FileText, GitBranch } from "lucide-react";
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

const servicePalette = ["#2563eb", "#0891b2", "#7c3aed", "#059669", "#d97706", "#db2777"];
function serviceColor(name: string): string {
  let hash = 0;
  for (let i = 0; i < name.length; i += 1) hash = (hash * 31 + name.charCodeAt(i)) >>> 0;
  return servicePalette[hash % servicePalette.length]!;
}

export function TraceTreeViewer({
  host,
  service,
  traceID,
  startsAt,
  endsAt,
  allowed,
}: {
  host: PraxisMonitoringHost;
  service: string;
  traceID: string;
  startsAt: string;
  endsAt: string;
  allowed: boolean;
}) {
  const [traces, setTraces] = useState<TraceSummary[]>([]);
  const [loadingList, setLoadingList] = useState(false);
  const [listError, setListError] = useState("");
  const [selectedId, setSelectedId] = useState<string>("");
  const [detail, setDetail] = useState<TraceDetail | null>(null);
  const [loadingDetail, setLoadingDetail] = useState(false);
  const [detailError, setDetailError] = useState("");
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [inspectedSpan, setInspectedSpan] = useState<string>("");

  const loadDetail = useCallback(async (id: string) => {
    setSelectedId(id);
    setLoadingDetail(true);
    setDetailError("");
    setInspectedSpan("");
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
      if (list.length > 0 && (!selectedId || !list.some((item) => item.trace_id === selectedId))) {
        void loadDetail(list[0]!.trace_id);
      }
    } catch {
      setListError("无法从 Tempo 检索链路列表，请检查观测管线状态。");
    } finally {
      setLoadingList(false);
    }
  }, [allowed, endsAt, host, loadDetail, selectedId, service, startsAt, traceID]);

  useEffect(() => {
    if (allowed) void searchTraces();
    // Initial load only
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [allowed]);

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

  const totalMs = Math.max(detail?.total_duration_ms ?? 1, 0.001);

  const renderSpanNode = (node: TraceSpanNode, depth: number) => {
    const hasChildren = Boolean(node.children && node.children.length > 0);
    const isExpanded = expanded.has(node.span_id);
    const isInspected = inspectedSpan === node.span_id;
    const leftPct = Math.min(100, Math.max(0, (node.start_offset_ms / totalMs) * 100));
    const widthPct = Math.min(100 - leftPct, Math.max(1.2, (node.duration_ms / totalMs) * 100));
    const isErr = node.status === "error";
    const barColor = isErr ? "#dc2626" : serviceColor(node.service);

    return (
      <div key={node.span_id} style={{ borderBottom: "1px solid #f1f5f9" }}>
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "minmax(180px, 1.3fr) minmax(110px, 1fr) 72px",
            alignItems: "center",
            gap: "10px",
            padding: "7px 10px",
            background: isInspected ? "#eff6ff" : isErr ? "#fef2f2" : "transparent",
            cursor: "pointer",
            fontSize: "13px",
          }}
          onClick={() => setInspectedSpan(isInspected ? "" : node.span_id)}
        >
          <div style={{ display: "flex", alignItems: "center", gap: "6px", paddingLeft: `${depth * 18}px`, minWidth: 0 }}>
            {hasChildren ? (
              <button
                type="button"
                aria-label={isExpanded ? "折叠子调用" : "展开子调用"}
                onClick={(e) => { e.stopPropagation(); toggleNode(node.span_id); }}
                style={{ border: 0, background: "transparent", padding: "2px", cursor: "pointer", display: "inline-flex", color: "#475569" }}
              >
                {isExpanded ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
              </button>
            ) : (
              <span style={{ width: "19px", display: "inline-block" }} />
            )}
            <span
              style={{
                fontSize: "11px",
                fontWeight: 600,
                padding: "1px 6px",
                borderRadius: "4px",
                background: `${barColor}18`,
                color: barColor,
                whiteSpace: "nowrap",
              }}
            >
              {node.service}
            </span>
            <span style={{ fontWeight: 500, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }} title={node.operation}>
              {node.operation}
            </span>
            {isErr && <AlertTriangle size={14} color="#dc2626" aria-label="错误" />}
          </div>
          <div style={{ position: "relative", height: "14px", background: "#f1f5f9", borderRadius: "4px", overflow: "hidden" }}>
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
          <div style={{ textAlign: "right", fontFamily: "monospace", fontSize: "12px", color: isErr ? "#dc2626" : "#334155" }}>
            {node.duration_ms.toFixed(1)} ms
          </div>
        </div>
        {isInspected && (
          <div style={{ padding: "8px 14px 10px", marginLeft: `${depth * 18 + 26}px`, background: "#f8fafc", borderLeft: `3px solid ${barColor}`, fontSize: "12px" }}>
            <div style={{ display: "flex", gap: "16px", flexWrap: "wrap", color: "#475569", marginBottom: "6px" }}>
              <span>Span ID: <code>{node.span_id}</code></span>
              {node.parent_span_id && <span>Parent: <code>{node.parent_span_id}</code></span>}
              <span>起始偏移: +{node.start_offset_ms.toFixed(2)}ms</span>
              <span>状态: <strong style={{ color: isErr ? "#dc2626" : "#047857" }}>{node.status}</strong></span>
            </div>
            {node.attributes && Object.keys(node.attributes).length > 0 ? (
              <div style={{ display: "flex", flexWrap: "wrap", gap: "6px" }}>
                {Object.entries(node.attributes).map(([k, v]) => (
                  <code key={k} style={{ background: "#fff", border: "1px solid #e2e8f0", borderRadius: "4px", padding: "2px 6px" }}>
                    {k}={v}
                  </code>
                ))}
              </div>
            ) : (
              <span style={{ color: "#94a3b8" }}>无额外安全属性标签</span>
            )}
          </div>
        )}
        {hasChildren && isExpanded && node.children!.map((child) => renderSpanNode(child, depth + 1))}
      </div>
    );
  };

  return (
    <section style={{ gridColumn: "1 / -1", width: "100%", marginTop: "20px", display: "grid", gap: "16px" }}>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", flexWrap: "wrap", gap: "8px" }}>
        <div style={{ display: "flex", alignItems: "center", gap: "8px" }}>
          <GitBranch size={17} />
          <h3 style={{ margin: 0, fontSize: "15px" }}>站内树形调用链与关联日志（Tempo + Loki）</h3>
        </div>
        <Button type="button" variant="outline" disabled={loadingList} onClick={() => void searchTraces()}>
          <RefreshCw size={14} /> {loadingList ? "检索中…" : "检索最近链路"}
        </Button>
      </div>

      {listError && <p className="pm-form-error" role="alert">{listError}</p>}

      <div style={{ display: "grid", gridTemplateColumns: "minmax(250px, 0.85fr) minmax(0, 2fr)", gap: "16px", alignItems: "start", width: "100%" }}>
        {/* Left: Trace List */}
        <div style={{ border: "1px solid #e2e8f0", borderRadius: "10px", background: "#fff", overflow: "hidden" }}>
          <div style={{ padding: "10px 12px", borderBottom: "1px solid #e2e8f0", fontWeight: 600, fontSize: "13px", background: "#f8fafc" }}>
            最近链路（{traces.length} 条）
          </div>
          <div style={{ maxHeight: "520px", overflowY: "auto" }}>
            {traces.length === 0 ? (
              <div style={{ padding: "20px", textAlign: "center", color: "#64748b", fontSize: "13px" }}>
                {loadingList ? "正在加载链路…" : "当前时间范围内暂无链路记录"}
              </div>
            ) : (
              traces.map((tr) => {
                const active = tr.trace_id === selectedId;
                return (
                  <button
                    key={tr.trace_id}
                    type="button"
                    onClick={() => void loadDetail(tr.trace_id)}
                    style={{
                      width: "100%",
                      textAlign: "left",
                      border: 0,
                      borderBottom: "1px solid #f1f5f9",
                      padding: "10px 12px",
                      background: active ? "#eff6ff" : "#fff",
                      cursor: "pointer",
                      display: "grid",
                      gap: "4px",
                    }}
                  >
                    <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: "8px" }}>
                      <strong style={{ fontSize: "13px", color: "#0f172a", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                        {tr.root_operation || tr.trace_id}
                      </strong>
                      <span style={{ fontSize: "12px", fontFamily: "monospace", color: tr.duration_ms > 250 ? "#b45309" : "#475569", whiteSpace: "nowrap" }}>
                        {tr.duration_ms} ms
                      </span>
                    </div>
                    <div style={{ display: "flex", justifyContent: "space-between", fontSize: "11.5px", color: "#64748b" }}>
                      <span>{tr.root_service || "unknown"}</span>
                      <code>{tr.trace_id.slice(0, 12)}…</code>
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </div>

        {/* Right: Tree-Expandable Span Waterfall + Correlated Logs */}
        <div style={{ border: "1px solid #e2e8f0", borderRadius: "10px", background: "#fff", overflow: "hidden", minWidth: 0 }}>
          <div style={{ padding: "10px 12px", borderBottom: "1px solid #e2e8f0", background: "#f8fafc", display: "flex", justifyContent: "space-between", alignItems: "center", flexWrap: "wrap", gap: "8px" }}>
            <div style={{ fontSize: "13px" }}>
              {detail ? (
                <>
                  <strong>Trace</strong> <code>{detail.trace_id}</code> · 总耗时 <strong>{detail.total_duration_ms.toFixed(1)} ms</strong> · {detail.span_count} Spans
                  {detail.error_count > 0 && <span style={{ color: "#dc2626", marginLeft: "8px", fontWeight: 600 }}>异常 {detail.error_count}</span>}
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
          {loadingDetail && <div style={{ padding: "20px", textAlign: "center", color: "#64748b", fontSize: "13px" }}>正在构建树形调用链与关联日志…</div>}
          {!loadingDetail && detail && (
            <>
              <div style={{ maxHeight: "360px", overflowY: "auto" }}>
                {(detail.roots ?? []).map((root) => renderSpanNode(root, 0))}
              </div>
              <div style={{ borderTop: "1px solid #e2e8f0", padding: "10px 12px", background: "#fafafa" }}>
                <div style={{ display: "flex", alignItems: "center", gap: "6px", fontWeight: 600, fontSize: "13px", marginBottom: "8px" }}>
                  <FileText size={14} /> 关联日志（Loki · {detail.logs?.length ?? 0} 条）
                </div>
                {!detail.logs || detail.logs.length === 0 ? (
                  <div style={{ fontSize: "12px", color: "#94a3b8" }}>该 Trace 暂无匹配 `trace_id` 的 Loki 日志记录。</div>
                ) : (
                  <div style={{ maxHeight: "180px", overflowY: "auto", display: "grid", gap: "4px", fontFamily: "monospace", fontSize: "11.5px" }}>
                    {detail.logs.map((log, idx) => (
                      <div key={idx} style={{ background: "#fff", border: "1px solid #e2e8f0", borderRadius: "4px", padding: "4px 8px", whiteSpace: "pre-wrap", wordBreak: "break-all" }}>
                        <span style={{ color: "#64748b", marginRight: "8px" }}>{new Date(log.timestamp_ms).toLocaleTimeString()}</span>
                        <span style={{ color: serviceColor(log.service), fontWeight: 600, marginRight: "8px" }}>[{log.service}]</span>
                        <span>{log.line}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </>
          )}
        </div>
      </div>
    </section>
  );
}
