import { createHash } from "node:crypto";
import { readFile, readdir, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const output = resolve(root, "../backend/internal/httpapi/frontendmodule/assets");
const entry = "praxis-monitoring-module.v0.1.15.js";
const moduleBasePath = "/praxis/modules/praxis-monitoring/0.1.15";
const bytes = await readFile(resolve(output, entry));
const source = bytes.toString("utf8");
for (const forbidden of ["process.env.NODE_ENV", "sourceMappingURL=", "BEGIN PRIVATE KEY", "Authorization: Bearer", "@layer base{", ":root,:host{", "*,:after,:before,::backdrop", "button,input,select,optgroup,textarea", ".visible{", ".fixed{", ".container{"]) {
  if (source.includes(forbidden)) throw new Error(`frontend asset contains forbidden browser artifact: ${forbidden}`);
}
for (const file of await sourceFiles(resolve(root, "src"))) {
  const content = await readFile(file, "utf8");
  for (const forbidden of ["dangerouslySetInnerHTML", ".innerHTML", "eval(", "new Function(", "localStorage", "sessionStorage", "document.cookie"]) {
    if (content.includes(forbidden)) throw new Error(`frontend source contains forbidden content sink or credential store: ${forbidden}`);
  }
}
const digest = createHash("sha256").update(bytes).digest("hex");
const integrity = `sha256-${createHash("sha256").update(bytes).digest("base64")}`;
const capability = "monitoring.overview.read";
const expertLinkCapability = "monitoring.expert_link.read";
const route = (path, exported, required = [capability]) => ({ path, export: exported, required_capabilities: required });
const navigation = (key, routePath, icon, en, zh, ja, required = [capability]) => ({ group: "overview", key, route: routePath, icon, labels: { "en-US": en, "zh-CN": zh, "ja-JP": ja }, required_capabilities: required });

const descriptor = {
  schema: "praxis-console-source-module-v1",
  module_key: "praxis-monitoring",
  owner_service: "praxis-monitoring",
  version: "0.1.15",
  shell_contract_version: "praxis-console-shell-v1",
  frontend_entry: `${moduleBasePath}/${entry}`,
  content_digest_sha256: digest,
  integrity,
  routes: [
    route("/monitoring/overview", "mountPraxisMonitoringOverview"),
    route("/monitoring/services", "mountPraxisMonitoringServices"),
    route("/monitoring/capacity", "mountPraxisMonitoringCapacity"),
    route("/monitoring/queues", "mountPraxisMonitoringQueues"),
    route("/monitoring/dependencies", "mountPraxisMonitoringDependencies"),
    route("/monitoring/slo", "mountPraxisMonitoringSLO"),
    route("/monitoring/alerts", "mountPraxisMonitoringAlerts"),
    route("/monitoring/diagnosis", "mountPraxisMonitoringDiagnosis"),
    route("/monitoring/traces", "mountPraxisMonitoringTraces", [capability, expertLinkCapability]),
    route("/monitoring/controls", "mountPraxisMonitoringControls", [capability, "monitoring.maintenance.manage"]),
    route("/monitoring/pipeline", "mountPraxisMonitoringPipeline"),
  ],
  navigation: [
    navigation("monitoring-overview", "/monitoring/overview", "activity", "Monitoring", "监控概览", "監視概要"),
    navigation("monitoring-services", "/monitoring/services", "server", "Services", "服务", "サービス"),
    navigation("monitoring-capacity", "/monitoring/capacity", "activity", "Capacity", "容量", "容量"),
    navigation("monitoring-queues", "/monitoring/queues", "activity", "Queues", "队列", "キュー"),
    navigation("monitoring-dependencies", "/monitoring/dependencies", "server", "Dependencies", "依赖", "依存関係"),
    navigation("monitoring-slo", "/monitoring/slo", "activity", "SLO and error budget", "SLO 与错误预算", "SLO とエラーバジェット"),
    navigation("monitoring-alerts", "/monitoring/alerts", "shield-check", "Alerts and incidents", "告警与事件", "アラートとインシデント"),
    navigation("monitoring-diagnosis", "/monitoring/diagnosis", "shield-check", "Diagnosis", "诊断", "診断"),
    navigation("monitoring-traces", "/monitoring/traces", "network", "Trace and logs", "Trace 与日志", "Trace とログ", [capability, expertLinkCapability]),
    navigation("monitoring-controls", "/monitoring/controls", "shield-check", "Controls", "处置", "コントロール", [capability, "monitoring.maintenance.manage"]),
    navigation("monitoring-pipeline", "/monitoring/pipeline", "network", "Monitoring pipeline", "监控流水线", "監視パイプライン"),
  ],
  api_bindings: [{ audience: "praxis-monitoring", path_prefixes: ["/api/monitoring-management/v1/"], methods: ["GET", "POST"], browser_session_path: "/api/monitoring/v1/auth" }],
  locales: ["en-US", "zh-CN", "ja-JP"],
  minimum_console_version: "0.1.0",
};

await writeFile(resolve(output, "module.json"), `${JSON.stringify(descriptor, null, 2)}\n`, { mode: 0o644 });

async function sourceFiles(directory) {
  const result = [];
  for (const entry of await readdir(directory, { withFileTypes: true })) {
    const path = resolve(directory, entry.name);
    if (entry.isDirectory()) result.push(...await sourceFiles(path));
    else if (entry.name.endsWith(".ts") || entry.name.endsWith(".tsx")) result.push(path);
  }
  return result;
}
