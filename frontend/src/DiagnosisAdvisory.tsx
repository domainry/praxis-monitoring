import { Sparkles, ScanSearch, ListChecks, ArrowRight, LoaderCircle } from "lucide-react";
import { createI18n } from "./i18n";
import { wording } from "./components/MonitoringCharts";
import { useRef, useEffect, useState } from "react";
import { Button } from "./components/ui";
import { readAdvisory, type DiagnosisCandidate } from "./project-client";
import type { PraxisMonitoringHost } from "./contracts";

export function DiagnosisAdvisory({
  host,
  onSelect,
}: {
  host: PraxisMonitoringHost;
  onSelect: (value: DiagnosisCandidate) => void;
}) {
  const i = createI18n(host.locale);
  const label = (zh:string,en:string,ja:string) => wording(i,zh,en,ja);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<Awaited<ReturnType<typeof readAdvisory>>>();
  const current = useRef<AbortController | null>(null);
  useEffect(() => () => current.current?.abort(), []);
  async function run() {
    current.current?.abort();
    const controller = (current.current = new AbortController());
    setBusy(true);
    setResult(undefined);
    try {
      const value = await readAdvisory(host, controller.signal);
      if (!controller.signal.aborted) setResult(value);
    } catch {
      if (!controller.signal.aborted) setResult({ primary:undefined, message: "诊断服务暂不可用，可继续查看原始证据和快照。" });
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  const primary = result?.primary;
  const review = primary?.owner === "guard" &&
    primary.directEvidence.some(item => ["review_queue","guard.review_queue"].includes(item.key)) &&
    host.hasCapability("guard_security_finding.read");
  const title = label("AI 辅助诊断","AI diagnosis","AI 診断");
  return (
    <section className="pm-advice" aria-label={title} aria-busy={busy}>
      <header>
        <span className="pm-advice-icon"><Sparkles size={21} aria-hidden="true"/></span>
        <div>
          <h2>{title}</h2>
          <p>{label("仅分析首要故障的脱敏数据，建议需人工确认。","Analyzes redacted data for the top finding. Actions require review.","最優先の問題の匿名化データを分析します。対応には確認が必要です。")}</p>
        </div>
        <Button disabled={busy} onClick={() => void run()}>
          {busy && <LoaderCircle size={16} aria-hidden="true"/>}
          {busy ? label("正在分析…","Analyzing…","分析中…") : primary ?
            label("重新分析","Analyze again","再分析") : label("分析首要故障","Analyze top finding","最優先の問題を分析")}
        </Button>
      </header>
      <div aria-live="polite">
        {result?.message && <p className="pm-advice-message">{result.message}</p>}
        {result?.primary && <>
          <div className="pm-advice-result">
            <div>
              <h3><ScanSearch size={17}/>{label("可能根因","Possible cause","考えられる原因")}</h3>
              <p>{result.summary}</p>
            </div>
            <div>
              <h3><ListChecks size={18}/>{label("建议动作","Next steps","推奨アクション")}</h3>
              <ol>{result.steps.map((step,index) => <li key={index}>{step}</li>)}</ol>
            </div>
          </div>
          <footer>
            <small>
              {result.model==="praxis-alerts-qwen2.5-1.5b" ? label("本地告警模型","Local model","ローカルモデル") : label("企业模型","Enterprise model","企業モデル")}
              {" · "}<time dateTime={result.generatedAt}>{i.date(result.generatedAt)}</time>
              {result.cached && label(" · 缓存结果"," · Cached"," · キャッシュ")}
            </small>
            <Button variant="outline" onClick={() => onSelect(result.primary)}>
              {label("查看诊断证据","View evidence","根拠を表示")}
            </Button>
            {review && <a href="#guard/reviews">{label("前往安全复核","Review requests","レビューへ")}<ArrowRight size={15}/></a>}
          </footer>
        </>}
      </div>
    </section>
  );
}
