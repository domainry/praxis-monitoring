import type { I18n } from "./i18n";

export function formatDuration(seconds: number | undefined, i18n: I18n): string {
  if (seconds === undefined) return "—";
  if (seconds < 60) return `${i18n.number(seconds)} ${i18n.t("seconds")}`;
  if (seconds < 3600) return `${i18n.number(seconds / 60)} ${i18n.t("minutes")}`;
  if (seconds < 86400) return `${i18n.number(seconds / 3600)} ${i18n.t("hours")}`;
  return `${i18n.number(seconds / 86400)} ${i18n.t("days")}`;
}

export function formatValue(value: number | undefined, unit: string, i18n: I18n): string {
  return value === undefined ? "—" : `${i18n.number(value)} ${unit}`;
}
