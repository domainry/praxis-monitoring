import assert from "node:assert/strict";
import {build} from "esbuild";
const {outputFiles}=await build({entryPoints:["src/project-client.ts"],write:false,bundle:true,format:"esm",platform:"node"});
const {readAdvisory,readAlertAdvice}=await import("data:text/javascript;base64,"+Buffer.from(outputFiles[0].contents).toString("base64"));
const now=new Date().toISOString();
const primary={candidate_id:"one",component:"db",module:"runtime",owner:"runtime",severity:"critical",confidence:"high",code:"dependency.unavailable",reason_code:"diagnosis.cause.dependency_unavailable",
 direct_evidence:[{kind:"dependency",key:"runtime.database",state:"unavailable",availability:"available",source:"runtime",unit:"ratio",values:[]}],correlative_evidence:[],exclusions:[],business_impact_code:"impact",immediate_action_code:"inspect",long_term_action_code:"repair",related_alerts:[],observed_at:now};
const advisory={classification:"inference",advisory_only:true,generated_at:now,summary:"检查数据库",evidence_codes:["runtime.database"],suggested_steps:["检查依赖"]};
const read=(ai)=>readAdvisory({async request(call){
 assert.equal(call.path,"/api/monitoring-management/v1/diagnosis/ai");
 return Response.json({deterministic:{status:"critical",primary_candidate:primary,candidates:[primary]},ai_diagnosis:ai});
}},new AbortController().signal);
const result=await read({status:"available",advisory});
assert.equal(result.primary.candidateId,"one");
assert.equal(result.steps[0],"检查依赖");
for(const status of ["disabled","quarantined","unavailable"]){
 const value=await read({status,advisory});
 assert.ok(value.message);
 assert.equal(value.summary,undefined);
}
await assert.rejects(read({status:"available",advisory:{...advisory,advisory_only:false}}));
const scoped=await readAlertAdvice({async request(call){
 const url=new URL(call.path,"https://test.invalid");
 assert.equal(url.searchParams.get("alert_fingerprint"),"1234567890abcdef");
 assert.equal(url.searchParams.get("alert_starts_at"),now);
 return Response.json({metrics:[{key:"pending_reviews",value:9,unit:"count"}],ai_diagnosis:{status:"disabled"}});
}},{fingerprint:"1234567890abcdef",startsAt:now},new AbortController().signal);
assert.equal(scoped.metrics.pending_reviews,9);
assert.ok(scoped.advice.message);
assert.equal(scoped.advice.summary,undefined);
