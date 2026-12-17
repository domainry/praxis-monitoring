import { Button } from "./ui";
import { useEffect, useRef, useState } from "react";
import { LineChart } from "echarts/charts";
import { GridComponent, LegendComponent, TooltipComponent } from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";
import * as echarts from "echarts/core";
import type { I18n } from "../i18n";
import { readHistory, type HistoryWindow, type HistorySeries, type Overview } from "../project-client";
import type { PraxisMonitoringHost } from "../contracts";
import { wording } from "./MonitoringCharts";

echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer]);

export type Sample = {time:number;healthy:number;unknown:number;findings:number};
export function record(previous:Sample[], value:Overview) {
  const time=Date.parse(value.generatedAt);
  if (!Number.isFinite(time) || time<= (previous.at(-1)?.time ?? 0)) return previous;
  return [...previous.slice(-59), {time,healthy:value.healthyOwnerCount,unknown:value.unknownOwnerCount,
    findings:value.diagnosis.candidates.filter(x=>!x.exclusions.length).length+value.alerts.items.length}];
}

type Range = "live" | HistoryWindow;
type Series = {label:string;color:string;points:[number,number|null][]};

export function TrendPanel({host,samples,i}:{host:PraxisMonitoringHost;samples:Sample[];i:I18n}) {
  const [range,setRange]=useState<Range>("24h");
  const [history,setHistory]=useState<HistorySeries>();
  const [failure,setFailure]=useState(false);
  const [retry,setRetry]=useState(0);
  const ref=useRef<HTMLDivElement>(null);
  const latest=samples.at(-1)?.time ?? 0;
  const bucket=Math.floor(latest/(range==="7d"?1800000:300000));
  useEffect(()=>{
    if(range==="live") return;
    const controller=new AbortController();
    setFailure(false);
    void readHistory(host,range,controller.signal).then(data=>{
      if(!controller.signal.aborted) setHistory(data);
    }).catch(()=>{if(!controller.signal.aborted) setFailure(true);});
    return ()=>controller.abort();
  },[range,host,bucket,retry]);

  const live=range==="live";
  const ready=live ? samples.length>1 : !!history?.points.length;
  const step=history?.step ?? 0;
  const ranges = {
    live: wording(i,"实时","Live","リアルタイム"),
    "24h": wording(i,"过去 24 小时","Last 24 hours","過去24時間"),
    "7d": wording(i,"过去 7 天","Last 7 days","過去7日間"),
  };
  useEffect(()=>{
    if (!ref.current || !ready || failure) return;
    const chart=echarts.init(ref.current);
    const clock=new Intl.DateTimeFormat(i.locale,{hour12:false,hour:"2-digit",minute:"2-digit",...(live?{second:"2-digit"}:range==="7d"?{month:"numeric",day:"numeric"}:{})});
    const primary=getComputedStyle(ref.current).getPropertyValue("--pm-action").trim() || "#2554ce";
    const series:Series[]=[];
    if(live){
      const labels={healthy:i.t("healthyOwners"),findings:i.t("activeFindings"),unknown:i.t("unknownSignals")};
      for(const key of ["healthy","findings","unknown"] as const){
        const points:Series["points"]=[];
        samples.forEach((s,n)=>{
          if(n && s.time-samples[n-1].time>75000) points.push([s.time-1,null]);
          points.push([s.time,s[key]]);
        });
        series.push({label:labels[key],color:key==="healthy"?primary:key==="findings"?"#bd394b":"#8999b6",points});
      }
    }else if(history){
      const byTime=new Map(history.points.map(p=>[p.time,p]));
      const labels={healthy:i.t("healthyOwners"),degraded:i.t("statusDegraded"),unavailable:i.t("pipelineDown"),unknown:i.t("unknown")};
      const colors={healthy:primary,degraded:"#c77a18",unavailable:"#bd394b",unknown:"#8999b6"};
      for(const key of ["healthy","degraded","unavailable","unknown"] as const){
        const points:Series["points"]=[];
        for(let t=history.start;t<=history.end;t+=history.step) points.push([t*1000,byTime.get(t)?.[key] ?? null]);
        series.push({label:labels[key],color:colors[key],points});
      }
    }
    chart.setOption({
      animation:false, color:series.map(v=>v.color),
      legend:{left:0,top:0,type:"scroll",itemWidth:14,itemHeight:8,textStyle:{fontSize:12}},
      tooltip:{trigger:"axis",confine:true,renderMode:"richText"},
      grid:{left:30,right:28,top:42,bottom:28},
      xAxis:{type:"time",axisLabel:{formatter:(value:number)=>clock.format(value),hideOverlap:true},splitNumber:live?4:7},
      yAxis:{type:"value",min:0,minInterval:1,splitNumber:4,splitLine:{lineStyle:{color:"#e5ebf4"}}},
      series:series.map((s,n)=>({type:"line",name:s.label,data:s.points,showSymbol:live || history?.points.length===1,
        symbolSize:6,connectNulls:false,lineStyle:{width:2,type:n===3?"dashed":"solid"},areaStyle:n===0?{opacity:.07}:undefined})),
    });
    const observer=new ResizeObserver(()=>chart.resize());
    observer.observe(ref.current);
    return ()=>{observer.disconnect();chart.dispose();};
  },[history,range,live,ready,failure,samples,i]);

  const hint=live ? wording(i,"当前页面最近 60 次观测，包含待查原因与告警","Last 60 page observations","直近60件の観測") :
    history ? wording(i,`按服务上报状态统计，每 ${step/60} 分钟取最后一次 · 有数据 ${history.points.length} / ${(history.end-history.start)/step+1} 个时段 · 空白表示未采集`,
      `Last reading per service every ${step/60} min · ${history.points.length} intervals with data · Gaps indicate missing data`,
      `${step/60}分ごとの最終報告 · ${history.points.length}件の観測 · 空白は未収集`) : "";
  return <section className="pm-viz pm-live">
    <header><h3>{wording(i,"服务状态趋势","Service status trends","サービス状態の推移")}</h3>
      <div>{(["live","24h","7d"] as const).map(v=><Button unstyled key={v} type="button" aria-pressed={range===v} onClick={()=>{
        if(v!==range){setHistory(undefined);setFailure(false);setRange(v);}
      }}>{ranges[v]}</Button>)}</div>
    </header>
    {failure && !live ? <p role="alert">{wording(i,"历史数据暂不可用","History unavailable","履歴を取得できません")} <Button unstyled onClick={()=>setRetry(n=>n+1)}>{i.t("retry")}</Button></p> :
      ready ? <><div ref={ref} role="img" aria-label={ranges[range]+" · "+hint}/><small>{hint}</small></> :
      <p role="status">{live?wording(i,"下一次刷新后显示实时曲线","Waiting for the next reading","次の観測を待っています"):history?wording(i,"所选时段还没有采样数据","No samples in this period","対象期間にデータがありません"):i.t("loading")}</p>}
  </section>;
}
