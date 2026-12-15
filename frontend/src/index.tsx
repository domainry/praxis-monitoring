import { createRoot } from "react-dom/client";
import { MonitoringPage } from "./MonitoringPage";
import { assertHost, monitoringCapabilities, type MountedPraxisMonitoringModule, type MonitoringView, type PraxisMonitoringHost } from "./contracts";
import styles from "./styles.css?inline";

const styleMarker = "praxis-monitoring-module-v0.1.14";
let mountCount = 0;

type Mount = (container: HTMLElement, host: PraxisMonitoringHost) => MountedPraxisMonitoringModule;
type SourceModuleRegistration = { moduleKey: string; ownerService: string; version: string; exports: Record<string, Mount> };

declare global {
  interface Window { __PRAXIS_CONSOLE_SOURCE_MODULE_REGISTRY_V1__?: { register(value: SourceModuleRegistration): void } }
}

function mount(container: HTMLElement, host: PraxisMonitoringHost, view: MonitoringView): MountedPraxisMonitoringModule {
  if (!(container instanceof HTMLElement)) throw new TypeError("Praxis Monitoring mount container is invalid");
  assertHost(host);
  if (!host.hasCapability(monitoringCapabilities.overview)) throw new TypeError("Praxis Monitoring capability is missing");
  ensureStyles(); mountCount += 1;
  const root = createRoot(container);
  root.render(<MonitoringPage host={host} view={view} />);
  let mounted = true;
  return { unmount() { if (!mounted) return; mounted = false; root.unmount(); mountCount -= 1; if (mountCount === 0) document.querySelector(`style[data-praxis-module="${styleMarker}"]`)?.remove(); } };
}

export const mountPraxisMonitoringOverview: Mount = (container, host) => mount(container, host, "overview");
export const mountPraxisMonitoringServices: Mount = (container, host) => mount(container, host, "services");
export const mountPraxisMonitoringCapacity: Mount = (container, host) => mount(container, host, "capacity");
export const mountPraxisMonitoringQueues: Mount = (container, host) => mount(container, host, "queues");
export const mountPraxisMonitoringDependencies: Mount = (container, host) => mount(container, host, "dependencies");
export const mountPraxisMonitoringSLO: Mount = (container, host) => mount(container, host, "slo");
export const mountPraxisMonitoringAlerts: Mount = (container, host) => mount(container, host, "alerts");
export const mountPraxisMonitoringDiagnosis: Mount = (container, host) => mount(container, host, "diagnosis");
export const mountPraxisMonitoringTraces: Mount = (container, host) => mount(container, host, "traces");
export const mountPraxisMonitoringControls: Mount = (container, host) => mount(container, host, "controls");
export const mountPraxisMonitoringPipeline: Mount = (container, host) => mount(container, host, "pipeline");

function ensureStyles(): void {
  if (document.querySelector(`style[data-praxis-module="${styleMarker}"]`)) return;
  const element = document.createElement("style"); element.dataset.praxisModule = styleMarker; element.textContent = styles; document.head.append(element);
}

window.__PRAXIS_CONSOLE_SOURCE_MODULE_REGISTRY_V1__?.register({
  moduleKey: "praxis-monitoring", ownerService: "praxis-monitoring", version: "0.1.14",
  exports: { mountPraxisMonitoringOverview, mountPraxisMonitoringServices, mountPraxisMonitoringCapacity, mountPraxisMonitoringQueues, mountPraxisMonitoringDependencies, mountPraxisMonitoringSLO, mountPraxisMonitoringAlerts, mountPraxisMonitoringDiagnosis, mountPraxisMonitoringTraces, mountPraxisMonitoringControls, mountPraxisMonitoringPipeline },
});

export type { MountedPraxisMonitoringModule, PraxisMonitoringHost } from "./contracts";
