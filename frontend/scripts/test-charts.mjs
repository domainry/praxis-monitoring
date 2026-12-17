import assert from "node:assert/strict";
import { build } from "esbuild";
import { createRequire } from "node:module";

const { outputFiles } = await build({
  stdin: {
    contents: `
      export { readHistory } from "./src/project-client";
      export { reading, sloMetrics } from "./src/presenters";
      export { record } from "./src/components/LiveTrend";
      import { QueueChart, Matrix } from "./src/components/MonitoringCharts";
      import { createI18n } from "./src/i18n";
      import { renderToStaticMarkup } from "react-dom/server";
      export function render(queues,locale) {
        const i=createI18n(locale);
        return renderToStaticMarkup(<><QueueChart items={queues} i={i}/>
          <Matrix overview={{capacities:[],dependencies:[],sloInputs:[],queues}} i={i} owners={["guard"]}/></>);
      }
    `,
    resolveDir: process.cwd(), loader: "tsx",
  },
  jsx: "automatic", bundle: true, packages: "external", platform: "node", format: "cjs", write: false,
});
const module = {exports:{}};
new Function("require","module",outputFiles[0].text)(createRequire(import.meta.url),module);
const {reading,record,render,sloMetrics} = module.exports;
const meta = {availability:"available",known:true,stale:false,unit:"tasks"};
const q = {owner:"guard",key:"guard.review_queue",depth:2,oldestAgeSeconds:9,state:"stable",meta};
const stale = {...q, key:"guard.old",oldestAgeSeconds:310,meta:{...meta,stale:true}};
const absent = {...q, key:"guard.absent",meta:{...meta,availability:"not_configured",known:false}};
assert.equal(reading(stale),"stale");
assert.equal(reading(absent),"not_configured");
assert.equal(sloMetrics({meta,total:0}).state,"no_sample");
assert.equal(sloMetrics({meta,total:100,good:95,objective:.99}).state,"below_objective");
for(const locale of ["zh-CN","en-US","ja-JP"]){
  const html=render([q,stale,absent],locale);
  assert.match(html,/pm-ring/);
  assert.equal(html.match(/class="pm-bar"/g)?.length,1);
  assert.equal(html.match(/class="pm-blocks"/g)?.length,1);
}
const snapshot = {healthyOwnerCount:3,unknownOwnerCount:1,diagnosis:{candidates:[{exclusions:[]},{exclusions:["excluded"]}]},alerts:{items:[]}};
let points=[];
for(let n=0;n<63;n++) points=record(points,{...snapshot,generatedAt:new Date(1000+n*30000).toISOString()});
assert.equal(points.length,60);
assert.equal(points[0].findings,1);
assert.equal(record(points,{...snapshot,generatedAt:new Date(points.at(-1).time).toISOString()}),points);
console.log("Monitoring chart checks passed");
const {readHistory}=module.exports;
for (const [window,step,count] of [["24h",300,288],["7d",1800,336]]) {
  const source={window,start:600,end:600+step*(count-1),step,points:[{time:600,healthy:2,degraded:1,unavailable:0,unknown:1}]};
  const host={async request(input){
    assert.equal(input.path,"/api/monitoring-management/v1/history?window="+window);
    return Response.json(source);
  }};
  const signal=new AbortController().signal;
  const result=await readHistory(host,window,signal);
  assert.equal(result.points.length,1);
  source.points[0].time+=1;
  await assert.rejects(readHistory(host,window,signal));
}
