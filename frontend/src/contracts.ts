export const monitoringAudience = "praxis-monitoring" as const;
export type SupportedLocale = "en-US" | "zh-CN" | "ja-JP";
export type MonitoringView = "overview" | "services" | "capacity" | "queues" | "dependencies" | "slo" | "alerts" | "diagnosis" | "traces" | "controls" | "pipeline";

export const monitoringCapabilities = {
  overview: "monitoring.overview.read",
  expertLink: "monitoring.expert_link.read",
  acknowledge: "monitoring.alert.acknowledge",
  note: "monitoring.incident.note",
  maintenance: "monitoring.maintenance.manage",
} as const;

export interface BrokerRequest {
  audience: typeof monitoringAudience;
  path: string;
  init?: RequestInit;
}

export interface PraxisMonitoringHost {
  locale: string;
  hasCapability(capability: string): boolean;
  request(input: BrokerRequest): Promise<Response>;
  requestActionAssurance(): Promise<string>;
}

export interface MountedPraxisMonitoringModule { unmount(): void }

export function assertHost(value: PraxisMonitoringHost): void {
  if (!value || typeof value.locale !== "string" || typeof value.hasCapability !== "function" ||
      typeof value.request !== "function" || typeof value.requestActionAssurance !== "function") {
    throw new TypeError("Praxis Monitoring host contract is invalid");
  }
}
