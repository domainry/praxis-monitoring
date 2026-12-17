import React, { useCallback, useEffect, useState } from "react";
import { monitoringAudience, type PraxisMonitoringHost } from "./contracts";
import { Button, Input, Select, SelectOption } from "./components/ui";

interface DiagnosticItem {
  snapshot_id: string;
  target_service: string;
  category: string;
  severity: string;
  summary: string;
  root_cause_hint?: string;
  created_at: string;
}

interface DataControlItem {
  command_id: string;
  action: string;
  target_service: string;
  reason: string;
  status: string;
  created_by: string;
  created_at: string;
}

interface ScheduleItem {
  task_id: string;
  name: string;
  cron_expr: string;
  target_service: string;
  status: string;
  last_run_id?: string;
  last_run_status?: string;
}

export function OperationsWorkbench({ host }: { host: PraxisMonitoringHost }) {
  const panel = React.useId();
  const [tab, setTab] = useState<"diagnostics" | "data_control" | "schedules">("diagnostics");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();
  const [notice, setNotice] = useState<string>();

  const [diagnostics, setDiagnostics] = useState<DiagnosticItem[]>([]);
  const [diagTotal, setDiagTotal] = useState(0);
  const [diagPage, setDiagPage] = useState(1);
  const [diagPageSize, setDiagPageSize] = useState(20);

  const [controls, setControls] = useState<DataControlItem[]>([]);
  const [ctrlTotal, setCtrlTotal] = useState(0);
  const [ctrlPage, setCtrlPage] = useState(1);
  const [ctrlPageSize, setCtrlPageSize] = useState(20);
  const [ctrlAction, setCtrlAction] = useState("reconcile");
  const [ctrlTarget, setCtrlTarget] = useState("praxis-llm-usage");
  const [ctrlReason, setCtrlReason] = useState("");

  const [schedules, setSchedules] = useState<ScheduleItem[]>([]);
  const [schedTotal, setSchedTotal] = useState(0);
  const [schedPage, setSchedPage] = useState(1);
  const [schedPageSize, setSchedPageSize] = useState(20);

  const loadTab = useCallback(async () => {
    setLoading(true);
    setError(undefined);
    try {
      if (tab === "diagnostics") {
        const res = await host.request({
          audience: monitoringAudience,
          path: `/api/monitoring-operations/v1/diagnostics?page=${diagPage}&page_size=${diagPageSize}`,
          init: { method: "GET", headers: { Accept: "application/json" } },
        });
        const data = await res.json() as { items?: DiagnosticItem[]; total?: number; error?: string };
        if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
        setDiagnostics(data.items ?? []);
        setDiagTotal(data.total ?? 0);
      } else if (tab === "data_control") {
        const res = await host.request({
          audience: monitoringAudience,
          path: `/api/monitoring-operations/v1/data-control?page=${ctrlPage}&page_size=${ctrlPageSize}`,
          init: { method: "GET", headers: { Accept: "application/json" } },
        });
        const data = await res.json() as { items?: DataControlItem[]; total?: number; error?: string };
        if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
        setControls(data.items ?? []);
        setCtrlTotal(data.total ?? 0);
      } else {
        const res = await host.request({
          audience: monitoringAudience,
          path: `/api/monitoring-operations/v1/schedules?page=${schedPage}&page_size=${schedPageSize}`,
          init: { method: "GET", headers: { Accept: "application/json" } },
        });
        const data = await res.json() as { items?: ScheduleItem[]; total?: number; error?: string };
        if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
        setSchedules(data.items ?? []);
        setSchedTotal(data.total ?? 0);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [host, tab, diagPage, diagPageSize, ctrlPage, ctrlPageSize, schedPage, schedPageSize]);

  useEffect(() => {
    void loadTab();
  }, [loadTab]);

  async function runDiagnosticProbe() {
    setLoading(true);
    setError(undefined);
    setNotice(undefined);
    try {
      const res = await host.request({
        audience: monitoringAudience,
        path: "/api/monitoring-operations/v1/diagnostics",
        init: {
          method: "POST",
          headers: { Accept: "application/json", "Content-Type": "application/json" },
          body: JSON.stringify({
            target_service: "praxis-control",
            category: "health_snapshot",
            severity: "info",
            summary: "手动触发企业运行面诊断快照",
            root_cause_hint: "各核心依赖状态已采样",
          }),
        },
      });
      const data = await res.json() as { error?: string };
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      setNotice("诊断快照已生成");
      await loadTab();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  async function submitDataControl(event: React.FormEvent) {
    event.preventDefault();
    if (!ctrlReason.trim()) {
      setError("请填写运维控制原因（用于审计留痕）");
      return;
    }
    setLoading(true);
    setError(undefined);
    setNotice(undefined);
    try {
      const res = await host.request({
        audience: monitoringAudience,
        path: "/api/monitoring-operations/v1/data-control",
        init: {
          method: "POST",
          headers: { Accept: "application/json", "Content-Type": "application/json" },
          body: JSON.stringify({
            action: ctrlAction,
            target_service: ctrlTarget,
            reason: ctrlReason.trim(),
          }),
        },
      });
      const data = await res.json() as { error?: string };
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      setCtrlReason("");
      setNotice(`已下发数据面控制指令：${ctrlAction}`);
      await loadTab();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  async function recoverRun(runId: string) {
    setLoading(true);
    setError(undefined);
    setNotice(undefined);
    try {
      const res = await host.request({
        audience: monitoringAudience,
        path: `/api/monitoring-operations/v1/schedules/runs/${encodeURIComponent(runId)}/recover`,
        init: { method: "POST", headers: { Accept: "application/json" } },
      });
      const data = await res.json() as { error?: string };
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      setNotice(`已触发失败任务 ${runId} 的死信恢复`);
      await loadTab();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  return (
    <section className="pm-evidence-section" aria-label="企业运维诊断与数据修复" style={{ marginTop: "20px" }}>
      <header style={{ display: "flex", justifyContent: "space-between", alignItems: "center", flexWrap: "wrap", gap: "8px", marginBottom: "12px" }}>
        <div>
          <h2 style={{ margin: 0, fontSize: "16px", fontWeight: 600 }}>企业运维工作台</h2>
          <p style={{ margin: "2px 0 0", fontSize: "12px", color: "var(--pm-muted, #64748b)" }}>诊断快照、数据修复/暂停/重放与调度死信恢复</p>
        </div>
      </header>
      <div data-praxis-tabs role="tablist" aria-label="企业运维工作台">
        {([["diagnostics", "诊断快照"], ["data_control", "数据修复控制"], ["schedules", "调度与死信恢复"]] as const).map(([key, title]) => (
          <button key={key} type="button" role="tab" id={`${panel}-${key}`} aria-controls={panel}
            aria-selected={tab === key} tabIndex={tab === key ? 0 : -1} onClick={() => setTab(key)}>{title}</button>
        ))}
      </div>
      <div role="tabpanel" id={panel} aria-labelledby={`${panel}-${tab}`}>
      {notice ? <div role="status" style={{ padding: "8px 12px", marginBottom: "10px", borderRadius: "6px", background: "#ecfdf5", color: "#065f46", fontSize: "13px" }}>{notice}</div> : null}
      {error ? <div role="alert" style={{ padding: "8px 12px", marginBottom: "10px", borderRadius: "6px", background: "#fef2f2", color: "#991b1b", fontSize: "13px" }}>{error}</div> : null}

      {tab === "diagnostics" ? (
        <div>
          <div style={{ display: "flex", justifyContent: "flex-end", marginBottom: "8px" }}>
            <Button onClick={() => { void runDiagnosticProbe(); }} disabled={loading}>生成诊断快照</Button>
          </div>
          <div className="pm-table-wrap" data-praxis-records>
            <table className="pm-table">
              <thead><tr><th>快照 ID</th><th>服务</th><th>分类</th><th>级别</th><th>摘要</th><th>时间</th></tr></thead>
              <tbody>
                {diagnostics.length === 0 ? <tr><td colSpan={6} style={{ textAlign: "center", padding: "16px", color: "#64748b" }}>暂无诊断快照</td></tr> : null}
                {diagnostics.map((item) => (
                  <tr key={item.snapshot_id}>
                    <td><code>{item.snapshot_id}</code></td>
                    <td>{item.target_service}</td>
                    <td>{item.category}</td>
                    <td><span className="pm-badge">{item.severity}</span></td>
                    <td>{item.summary}</td>
                    <td>{item.created_at}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <footer className="pm-pagination">
            <span>共 {diagTotal} 条 · 第 {diagPage} / {Math.max(1, Math.ceil(diagTotal / diagPageSize))} 页</span>
            <div className="pm-pagination__controls">
              <label>
                <span>每页条数</span>
                <Select aria-label="每页条数" value={String(diagPageSize)} onChange={e => { setDiagPageSize(Number(e.target.value)); setDiagPage(1); }}>
                  <SelectOption value="10">10</SelectOption>
                  <SelectOption value="20">20</SelectOption>
                  <SelectOption value="50">50</SelectOption>
                  <SelectOption value="100">100</SelectOption>
                </Select>
              </label>
              <Button variant="outline" disabled={diagPage <= 1 || loading} onClick={() => setDiagPage((p) => Math.max(1, p - 1))}>上一页</Button>
              <Button variant="outline" disabled={diagPage * diagPageSize >= diagTotal || loading} onClick={() => setDiagPage((p) => p + 1)}>下一页</Button>
            </div>
          </footer>
        </div>
      ) : null}

      {tab === "data_control" ? (
        <div>
          <form onSubmit={submitDataControl} style={{ display: "flex", gap: "8px", flexWrap: "wrap", alignItems: "center", marginBottom: "12px" }}>
            <Select aria-label="控制动作" value={ctrlAction} onChange={(e) => setCtrlAction(e.target.value)}>
              <SelectOption value="pause">暂停写入 (pause)</SelectOption>
              <SelectOption value="resume">恢复写入 (resume)</SelectOption>
              <SelectOption value="reconcile">数据对账修复 (reconcile)</SelectOption>
              <SelectOption value="replay">事件重放 (replay)</SelectOption>
            </Select>
            <Input value={ctrlTarget} onChange={(e) => setCtrlTarget(e.target.value)} placeholder="目标服务 (如 praxis-llm-usage)" />
            <Input value={ctrlReason} onChange={(e) => setCtrlReason(e.target.value)} placeholder="操作原因（必填，审计留痕）" />
            <Button type="submit" disabled={loading}>执行指令</Button>
          </form>
          <div className="pm-table-wrap" data-praxis-records>
            <table className="pm-table">
              <thead><tr><th>指令 ID</th><th>动作</th><th>目标服务</th><th>原因</th><th>状态</th><th>操作人</th></tr></thead>
              <tbody>
                {controls.length === 0 ? <tr><td colSpan={6} style={{ textAlign: "center", padding: "16px", color: "#64748b" }}>暂无数据控制指令记录</td></tr> : null}
                {controls.map((item) => (
                  <tr key={item.command_id}>
                    <td><code>{item.command_id}</code></td>
                    <td><span className="pm-badge">{item.action}</span></td>
                    <td>{item.target_service}</td>
                    <td>{item.reason}</td>
                    <td><span className="pm-badge">{item.status}</span></td>
                    <td>{item.created_by}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <footer className="pm-pagination">
            <span>共 {ctrlTotal} 条 · 第 {ctrlPage} / {Math.max(1, Math.ceil(ctrlTotal / ctrlPageSize))} 页</span>
            <div className="pm-pagination__controls">
              <label>
                <span>每页条数</span>
                <Select aria-label="每页条数" value={String(ctrlPageSize)} onChange={e => { setCtrlPageSize(Number(e.target.value)); setCtrlPage(1); }}>
                  <SelectOption value="10">10</SelectOption>
                  <SelectOption value="20">20</SelectOption>
                  <SelectOption value="50">50</SelectOption>
                  <SelectOption value="100">100</SelectOption>
                </Select>
              </label>
              <Button variant="outline" disabled={ctrlPage <= 1 || loading} onClick={() => setCtrlPage((p) => Math.max(1, p - 1))}>上一页</Button>
              <Button variant="outline" disabled={ctrlPage * ctrlPageSize >= ctrlTotal || loading} onClick={() => setCtrlPage((p) => p + 1)}>下一页</Button>
            </div>
          </footer>
        </div>
      ) : null}

      {tab === "schedules" ? (
        <div>
          <div className="pm-table-wrap" data-praxis-records>
            <table className="pm-table">
              <thead><tr><th>任务 ID</th><th>名称</th><th>Cron</th><th>目标服务</th><th>状态</th><th>操作</th></tr></thead>
              <tbody>
                {schedules.length === 0 ? <tr><td colSpan={6} style={{ textAlign: "center", padding: "16px", color: "#64748b" }}>暂无受控调度任务</td></tr> : null}
                {schedules.map((item) => (
                  <tr key={item.task_id}>
                    <td><code>{item.task_id}</code></td>
                    <td>{item.name}</td>
                    <td><code>{item.cron_expr}</code></td>
                    <td>{item.target_service}</td>
                    <td><span className="pm-badge">{item.status}</span></td>
                    <td>
                      {item.last_run_id && item.last_run_status === "dead_letter" ? (
                        <Button variant="outline" disabled={loading} onClick={() => { void recoverRun(item.last_run_id!); }}>恢复死信</Button>
                      ) : <span>-</span>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <footer className="pm-pagination">
            <span>共 {schedTotal} 条 · 第 {schedPage} / {Math.max(1, Math.ceil(schedTotal / schedPageSize))} 页</span>
            <div className="pm-pagination__controls">
              <label>
                <span>每页条数</span>
                <Select aria-label="每页条数" value={String(schedPageSize)} onChange={e => { setSchedPageSize(Number(e.target.value)); setSchedPage(1); }}>
                  <SelectOption value="10">10</SelectOption>
                  <SelectOption value="20">20</SelectOption>
                  <SelectOption value="50">50</SelectOption>
                  <SelectOption value="100">100</SelectOption>
                </Select>
              </label>
              <Button variant="outline" disabled={schedPage <= 1 || loading} onClick={() => setSchedPage((p) => Math.max(1, p - 1))}>上一页</Button>
              <Button variant="outline" disabled={schedPage * schedPageSize >= schedTotal || loading} onClick={() => setSchedPage((p) => p + 1)}>下一页</Button>
            </div>
          </footer>
        </div>
      ) : null}
      </div>
    </section>
  );
}
