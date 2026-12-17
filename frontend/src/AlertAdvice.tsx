import {useEffect,useState} from "react";
import {Button} from "./components/ui";
import {ApiFailure,readAlertAdvice,type ActiveAlert} from "./project-client";
import type {PraxisMonitoringHost} from "./contracts";
import type {I18n} from "./i18n";

const signals:Record<string,[string,string]>={
 console:["控制台访问","重新打开控制台并进入一个业务页面"],
 identity:["企业登录","用测试成员完成一次企业单点登录"],
 secret:["密钥访问","由密钥管理员对已授权的连接执行一次连通性测试"],
 llm_gateway:["模型调用","在已发布的模型路由中试跑一条不含业务数据的短消息，试跑可能产生费用"],
 runtime:["研发环境","在已有工作区发一条测试消息，确认能收到回复"],
};
const impacts:Record<string,string>={
 PraxisGuardReviewQueueStalled:"待复核的消息可能无法继续处理。",
 PraxisNodeCapacityCritical:"新工作区可能无法启动。",
 PraxisControlCommandQueueStalled:"工作区创建、停止或移除可能延迟。",
 PraxisMonitoringPrometheusRuleIterationsMissed:"部分时段缺少规则结果，告警可能延迟。",
 PraxisMonitoringPrometheusRuleEvaluationFailing:"部分规则无法产生有效结果。",
};
export function planImpact(a:ActiveAlert){
 return impacts[a.alertName]??(a.alertName.endsWith("EvidenceUnknown")?"近期证据不足，暂时无法判断业务是否正常。":undefined);
}
const names:Record<string,string>={
 PraxisControlCommandQueueStalled:"工作区操作积压",
 PraxisNodeCapacityCritical:"节点可用资源即将耗尽",
 PraxisGuardReviewQueueStalled:"安全复核队列积压",
 PraxisMonitoringPrometheusRuleIterationsMissed:"监控规则有漏跑",
 PraxisMonitoringPrometheusRuleEvaluationFailing:"监控规则计算失败",
};
export function alertTitle(a:ActiveAlert,i:I18n){
 if(i.locale!=="zh-CN")return a.alertName;
 return names[a.alertName]??(a.alertName.endsWith("EvidenceUnknown")&&signals[a.owner]?signals[a.owner][0]+"缺少近期监测数据":a.alertName);
}
const labels:Record<string,string>={creation_queue:"待创建",stop_queue:"待停止",removal_queue:"待移除",oldest_seconds:"最长等待",disk_free_bytes:"磁盘可用",disk_used_ratio:"磁盘使用率",cpu_reserved_ratio:"CPU 预留",memory_reserved_ratio:"内存预留",pending_reviews:"待复核",missed_5m:"近 5 分钟估算漏跑",errors_5m:"近 5 分钟估算错误",max_duration_seconds:"最长采样耗时",interval_seconds:"调度间隔",observed_instances:"采集实例",unavailable_instances:"不可用实例",slo_samples:"服务指标样本"};
function format(k:string,v:number){
 if(k.endsWith("_bytes"))return (v/2**30).toFixed(1)+" GiB";
 if(k.endsWith("_ratio"))return (100*v).toFixed(1)+"%";
 if(k==="oldest_seconds"&&v>=3600)return (v/3600).toFixed(1)+" 小时";
 if(k.endsWith("_seconds"))return Number(v.toFixed(3))+" 秒";
 return Number(v.toFixed(2)).toString();
}
function guide(a:ActiveAlert,m:Record<string,number>){
 switch(a.alertName){
 case "PraxisControlCommandQueueStalled":return {step:"按积压类型恢复节点调度，先处理最早的工作区操作，避免重复创建。",verify:"对应操作的等待数量降至零。"};
 case "PraxisGuardReviewQueueStalled":return {step:m.pending_reviews===0?"当前队列已清空，等待告警恢复。":"由安全管理员先复核最早的待办，按命中内容逐条决定是否放行。确认告警不会移除待办。",verify:"待复核数量下降且不再持续积压。",review:true};
 case "PraxisNodeCapacityCritical":return {step:m.disk_used_ratio>=0.9?"先释放节点数据盘的构建缓存或扩容。保留数据库、工作区和持久卷。":"按预留比例排查资源紧张项。先暂停空闲工作区或增加节点容量，若用量已回落则无需重复清理。",verify:"资源使用率回落，容量页恢复正常。"};
 case "PraxisMonitoringPrometheusRuleIterationsMissed":return {step:m.missed_5m===0?"近五分钟没有新增漏跑，等待告警收敛。":m.max_duration_seconds>=m.interval_seconds?"规则耗时达到调度间隔，优先拆分耗时规则组并减少重复查询。":"先恢复监控主机持续运行，错开高负载编译。短耗时也发生漏跑时，核对休眠和时钟跳变记录。",verify:"连续五分钟漏跑和计算错误均为零。"};
 case "PraxisMonitoringPrometheusRuleEvaluationFailing":return {step:"运维人员应回退本次有问题的规则变更，校验表达式后重新加载。",verify:"所有规则正常，连续五分钟计算错误为零。"};
 }
 if(a.alertName.endsWith("EvidenceUnknown")&&signals[a.owner])return {step:(m.slo_samples===0?"当前服务样本为零，暂不能认定服务故障。":"缺少部分观测数据。")+signals[a.owner][1]+"。",verify:"等待两轮采集后复测。若业务成功但仍缺数据，由运维修复对应服务的指标上报。"};
 return {step:"先核对受影响服务的可用实例。若近期发布后可用实例减少，由服务负责人暂停发布并恢复健康版本。",verify:"确认服务恢复且当前告警解除。"};
}

export function AlertAdvice({host,alert}:{host:PraxisMonitoringHost;alert:ActiveAlert}){
 const [round,setRound]=useState(0);
 const [data,setData]=useState<Awaited<ReturnType<typeof readAlertAdvice>>>();
 const [error,setError]=useState("");
 const [expired,setExpired]=useState(false);
 useEffect(()=>{
  const controller=new AbortController();
  setData(undefined);setError("");setExpired(false);
  readAlertAdvice(host,alert,controller.signal).then(v=>{if(!controller.signal.aborted)setData(v)}).catch(e=>{
   if(controller.signal.aborted)return;
   const stale=e instanceof ApiFailure&&e.status===409;setExpired(stale);setError(stale?"这次告警已结束或已变化，请刷新列表。":"本次分析不可用，以下为预设指引。");
  });
  return ()=>controller.abort();
 },[host,alert.fingerprint,alert.startsAt,round]);
 const m=data?.metrics??{}, ai=data?.advice, plan=guide(alert,m);
 const busy=!data&&!error;
 return <section className="pm-next-steps pm-alert-plan" aria-live="polite">
 <h3>本次告警分析</h3>
 {Object.entries(m).filter(([k])=>labels[k]).map(([k,v])=><span key={k}>{labels[k]} <b>{format(k,v)}</b>{" "}</span>)}
 {busy&&<p>正在读取指标并请求企业模型分析…</p>}
 {error&&<p>{error}</p>}
 {ai?.summary?<><small>AI 推断 · {ai.model==="praxis-alerts-qwen2.5-1.5b"?"本地告警专用模型":ai.model} · {new Date(ai.generatedAt).toLocaleString(host.locale)}{ai.cached?" · 缓存":""}</small><p>{ai.summary}</p><h3>建议动作</h3><ol>{ai.steps.map((s,i)=><li key={i}>{s}</li>)}</ol></>:ai?.message&&<p>{ai.message}</p>}
 {!busy&&!expired&&<>
 {!ai?.steps?.length&&<><h3>预设处置建议</h3><p>{plan.step}</p></>}
 <h3>恢复标准</h3><p>{plan.verify}</p>
 {plan.review&&host.hasCapability("guard_security_finding.read")&&<a href="#guard/reviews">打开安全复核队列</a>}
 </>}
 <Button variant="outline" disabled={busy} onClick={()=>setRound(x=>x+1)}>复测本次告警</Button>
 </section>;
}
