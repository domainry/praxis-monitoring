import type { I18n } from "../i18n";
import { metricName } from "../presenters";

export function MetricName({ name, i18n }: { name: string; i18n: I18n }) {
  const label = metricName(name, i18n);
  return <span className="pm-metric-name">
    {label !== name && <span>{label}</span>}
    <code>{name}</code>
  </span>;
}
