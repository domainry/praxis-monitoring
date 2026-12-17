import { Button } from "./ui";
import { useState, type ReactNode } from "react";
import type { I18n } from "../i18n";
import type { Overview, SignalMeta, Queue, Dependency, SLOInput, MaintenanceWindow } from "../project-client";
import { formatDuration, formatValue, metricName, reading, signalLabel, sloMetrics } from "../presenters";

export const wording = (i: I18n, zh: string, en: string, ja: string) =>
  i.locale === "zh-CN" ? zh : i.locale === "ja-JP" ? ja : en;

const colors: Record<string,string> = {
  critical:"#bd394b", unavailable:"#bd394b", exhausted:"#bd394b", not_converging:"#bd394b", below_objective:"#bd394b",
  warning:"#c77a18", growing:"#c77a18", degraded:"#c77a18", unprocessed:"#c77a18",
  stable:"var(--pm-action)", normal:"var(--pm-action)", available:"var(--pm-action)", within_objective:"var(--pm-action)", clear:"var(--pm-action)", healthy:"var(--pm-action)",
  converging:"#5689e8", active:"var(--pm-action)", info:"var(--pm-action)", stale:"#616d93", no_sample:"#aabbd4",
  not_configured:"#dbe2ed", suppressed:"#93a5c2", unknown:"#7589a8",
};
const color = (s:string) => colors[s] ?? colors.unknown;
type Signal = {owner:string; key:string; meta:SignalMeta; state:string};
function fresh(item:Signal) {
  return item.meta.known && !item.meta.stale && item.meta.availability === "available";
}
export function Distribution({states,i,title}:{states:string[];i:I18n;title?:string}) {
  const counts = new Map<string,number>();
  for (const state of states) counts.set(state,(counts.get(state) ?? 0)+1);
  const entries = [...counts].sort((a,b)=> b[1]-a[1]);
  let offset = 0;
  return <section className="pm-viz">
    <h3>{title ?? wording(i,"状态分布","Status distribution","状態の内訳")}</h3>
    <div className="pm-distribution">
      <div className="pm-ring">
        <svg viewBox="0 0 120 120" aria-hidden="true">
          <circle cx="60" cy="60" r="51" fill="none" stroke="#edf1f7" strokeWidth="14"/>
          {entries.map(([state,n])=>{
            const length = n * 100 / states.length;
            const start=offset;
            offset+=length;
            return <circle key={state} cx="60" cy="60" r="51" fill="none" stroke={color(state)}
              transform="rotate(-90 60 60)" pathLength="100" strokeWidth="14"
              strokeDasharray={length - (entries.length>1 ? Math.min(.6,length*.15) : 0)+" 100"} strokeDashoffset={-start}/>;
          })}
        </svg>
        <div><b>{states.length}</b>{wording(i,"合计","Total","合計")}</div>
      </div>
      <ul>{entries.map(([s,n])=><li key={s}><i style={{background:color(s)}}/>{signalLabel(s,i)}<b>{n}</b>
        <span>{i.number(n*100/states.length,1)}%</span></li>)}</ul>
    </div>
  </section>;
}

export function Matrix({overview:o,i,owners}:{overview:Overview;i:I18n;owners:string[]}) {
  const [detail,setDetail]=useState<{owner:string;column:string}>();
  const columns: [string,(Signal & {value?:string})[]][] = [
    [i.t("capacityCount"),o.capacities.map(x=>({...x,value:x.utilizationRatio===undefined?undefined:i.number(100*x.utilizationRatio,2)+"%"}))],
    [i.t("queueCount"),o.queues.map(x=>({...x,value:formatValue(x.depth,x.meta.unit,i)}))],
    [i.t("dependencies"),o.dependencies.map(x=>({...x,value:x.latencySeconds!==undefined ? i.number(x.latencySeconds*1000,2)+" ms" :
      x.errorRatio!==undefined ? i.t("errorRate")+" "+i.number(x.errorRatio*100,2)+"%" : undefined}))],
    [wording(i,"达标率","SLO","達成率"),o.sloInputs.map(x=>{
      const metrics=sloMetrics(x);
      return {...x,...metrics,value:metrics.success===undefined?undefined:i.number(metrics.success*100,2)+"%"};
    })],
  ];
  const data=columns.map(([label,items])=>({label,items:items.map(x=>({...x,state:reading(x)}))}));
  const focus=data.find(c=>c.label===detail?.column)?.items.filter(x=>x.owner===detail?.owner && owners.includes(x.owner)) ?? [];
  const visibleOwners=owners.filter(owner=>data.some(c=>c.items.some(item=>item.owner===owner)));
  const tones=new Set(data.flatMap(c=>c.items.filter(x=>owners.includes(x.owner)).map(x=>color(x.state))));
  return <section className="pm-viz pm-matrix">
    <h3>{wording(i,"服务健康矩阵","Service health","サービスの状態")}</h3>
    <div className="pm-mgrid">
      <span/>{data.map(c=><span key={c.label}>{c.label}</span>)}
      {visibleOwners.map(owner=><div className="pm-mrow" key={owner}>
        <strong>{metricName(owner,i)}</strong>
        {data.map(c=>{
          const row=c.items.filter(x=>x.owner===owner);
          if (!row.length) return <span key={c.label}>—</span>;
          const current=detail?.owner===owner && detail.column===c.label;
          const label=metricName(owner,i)+" · "+c.label;
          return <Button unstyled type="button" className="pm-blocks" key={c.label} aria-pressed={current}
            aria-label={label+" · "+row.map(x=>metricName(x.key,i)+" "+signalLabel(x.state,i)).join(", ")}
            onClick={()=>setDetail(current ? undefined : {owner,column:c.label})}>
            {row.map(x=><i key={x.key} title={metricName(x.key,i)+" · "+signalLabel(x.state,i)} style={{background:color(x.state)}}/>)}
          </Button>;
        })}
      </div>)}
    </div>
    {visibleOwners.length<owners.length && <small className="pm-missing">
      {wording(i,"未上报指标","No readings","指標なし")} · {owners.filter(x=>!visibleOwners.includes(x)).map(x=>metricName(x,i)).join(" / ")}
    </small>}
    <div className="pm-key">{["normal","warning","critical","unknown","not_configured","no_sample","stale","converging"].filter(s=>tones.has(color(s)))
      .map(s=><span key={s}><i style={{background:color(s)}}/>{signalLabel(s,i)}</span>)}</div>
    <div aria-live="polite">
      {detail && focus.length ? <div className="pm-matrix-detail">
        <strong>{metricName(detail.owner,i)} · {detail.column}</strong>
        {focus.map(x=><span key={x.key}><i style={{background:color(x.state)}}/>{metricName(x.key,i)} · {signalLabel(x.state,i)}{fresh(x) && x.value && " · "+x.value}</span>)}
      </div> : <small>{wording(i,"每段代表一个指标，点选一组查看状态","Select a group to inspect its signals","グループを選択して指標を表示")}</small>}
    </div>
  </section>;
}

type Bar = {name:string; value:number; label:string; state?:string; target?:number};
function Bars({title,rows,i,scale=0,ascending=false}:{title:string;rows:Bar[];i:I18n;scale?:number;ascending?:boolean}) {
  const top=[...rows].sort((a,b)=>ascending?a.value-b.value:b.value-a.value).slice(0,6);
  const max=Math.max(scale,...top.map(r=>r.value)) || 1;
  return <section className="pm-viz">
    <h3>{title}{rows.length>6 && <small>6 / {rows.length}</small>}</h3>
    {!top.length && <p className="pm-viz-none">{wording(i,"暂无有效读数","No current readings","有効な測定値なし")}</p>}
    {top.map((row,index)=><div className="pm-bar" key={index} title={row.name+" · "+row.label}>
      <span>{row.name}</span><div><i style={{width:Math.min(100,row.value*100/max)+"%",background:row.state?color(row.state):"var(--pm-action)"}}/>
        {row.target!=null && <em style={{left:row.target*100/max+"%"}}/>}</div><b>{row.label}</b>
    </div>)}
  </section>;
}
export function Split({children}:{children:ReactNode}) { return <div className="pm-viz-split">{children}</div>; }
const name=(x:Signal,i:I18n)=>metricName(x.owner,i)+" · "+metricName(x.key,i);

export function QueueChart({items,i}:{items:Queue[];i:I18n}) {
  return <Split><Distribution states={items.map(reading)} i={i}/>
    <Bars title={i.t("oldest")} i={i} rows={items.filter(fresh).flatMap(x=>x.oldestAgeSeconds===undefined?[]:[
      {name:name(x,i),value:x.oldestAgeSeconds,label:formatDuration(x.oldestAgeSeconds,i),state:x.state}])}/>
  </Split>;
}
export function DependencyChart({items,i}:{items:Dependency[];i:I18n}) {
  const valid=items.filter(fresh);
  const latency=valid.some(x=>x.latencySeconds!==undefined);
  return <Split><Distribution states={items.map(reading)} i={i}/>
    <Bars title={i.t(latency?"latency":"errorRate")} i={i} rows={valid.flatMap(x=>{
      const v=latency?x.latencySeconds:x.errorRatio;
      return v===undefined?[]:[{name:name(x,i),value:v,label:latency?i.number(v*1000,2)+" ms":i.number(v*100,2)+"%"}];
    })}/>
  </Split>;
}
export function ObjectiveChart({items,i}:{items:SLOInput[];i:I18n}) {
  const values=items.map(x=>({...x,...sloMetrics(x)}));
  return <Split><Distribution states={values.map(x=>x.state)} i={i}/>
    <Bars title={i.t("successRatio")+" · "+wording(i,"竖线为目标","Tick = target","縦線は目標")} i={i} scale={1} ascending
      rows={values.flatMap(x=>x.success===undefined?[]:[{name:name(x,i),value:x.success,target:x.objective,label:i.number(x.success*100,2)+"%",state:x.state}])}/>
  </Split>;
}
export function EventChart({items,i}:{items:{severity:string;owner:string}[];i:I18n}) {
  const counts=new Map<string,number>();
  for(const item of items) counts.set(item.owner,(counts.get(item.owner)??0)+1);
  return <Split><Distribution states={items.map(x=>x.severity)} title={wording(i,"严重程度","Severity","重大度")} i={i}/>
    <Bars title={wording(i,"按服务统计","By service","サービス別")} rows={[...counts].map(([owner,n])=>({name:metricName(owner,i),value:n,label:String(n)}))} i={i}/>
  </Split>;
}

export function WindowChart({items,i}:{items:MaintenanceWindow[];i:I18n}) {
  const start=Math.min(...items.map(x=>Date.parse(x.startsAt)));
  const end=Math.max(...items.map(x=>Date.parse(x.endsAt)));
  if (!(end>start)) return null;
  return <section className="pm-viz">
    <h3>{wording(i,"本页维护时段","Maintenance on this page","このページのメンテナンス期間")}</h3>
    <div className="pm-time-axis"><span>{i.date(new Date(start).toISOString())}</span><span>{i.date(new Date(end).toISOString())}</span></div>
    {items.map(x=><div key={x.windowID} className="pm-bar pm-window" title={i.date(x.startsAt)+" – "+i.date(x.endsAt)}>
      <span>{metricName(x.owner,i)}</span><div><i style={{marginLeft:(Date.parse(x.startsAt)-start)*100/(end-start)+"%",
      width:(Date.parse(x.endsAt)-Date.parse(x.startsAt))*100/(end-start)+"%",background:x.status==="cancelled"?"#aabbd4":"var(--pm-action)"}}/></div>
    </div>)}
  </section>;
}
