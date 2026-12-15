import { BarChart } from "echarts/charts";
import { GridComponent, TooltipComponent } from "echarts/components";
import * as echarts from "echarts/core";
import { CanvasRenderer } from "echarts/renderers";
import { useEffect, useMemo, useRef } from "react";
import { metricName } from "../presenters";
import type { I18n } from "../i18n";
import type { Capacity } from "../project-client";

echarts.use([BarChart, GridComponent, TooltipComponent, CanvasRenderer]);

export function CapacityChart({ values, i18n }: { values: Capacity[]; i18n: I18n }) {
  const container = useRef<HTMLDivElement>(null);
  const visible = useMemo(() => values.filter((value): value is Capacity & { utilizationRatio: number } =>
    value.meta.known && !value.meta.stale && value.utilizationRatio !== undefined)
    .sort((left, right) => right.utilizationRatio - left.utilizationRatio).slice(0, 8), [values]);
  useEffect(() => {
    if (!container.current || !visible.length) return;
    const chart = echarts.init(container.current, undefined, { renderer: "canvas" });

    const categories = visible.map(value =>
      metricName(value.owner, i18n) + " · " + metricName(value.key, i18n)
    );
    const theme = getComputedStyle(container.current);
    chart.setOption({
      textStyle: { fontFamily: theme.fontFamily, fontSize: 13 },
      animation: false,
      grid: { left: 242, right: 58, top: 8, bottom: 24 },
      tooltip: { trigger: "axis", confine: true, valueFormatter: (value: unknown) => `${Number(value).toFixed(1)}%` },
      xAxis: {
        type: "value", min: 0, max: Math.max(100, Math.ceil(visible[0].utilizationRatio * 10) * 10),
        show: false,
      },
      yAxis: [{
        type: "category", inverse: true,
        data: categories,
        axisLabel: { color: "#334763", overflow: "truncate", width: 230, interval: 0 },
        axisTick: { show: false },
        axisLine: { show: false },
      }, {
        type: "category", inverse: true, position: "right",
        data: visible.map(item => i18n.number(item.utilizationRatio * 100, 2) + "%"),
        axisLabel: { color: "#17243b", fontWeight: 600, interval: 0 },
        axisTick: { show: false }, axisLine: { show: false },
      }],
      series: [{
        type: "bar", data: visible.map(value => value.utilizationRatio * 100),
        barWidth: 10, showBackground: true, backgroundStyle: { color: "#e9eef6", borderRadius: 5 },
        itemStyle: { color: theme.getPropertyValue("--pm-action").trim() || "#2554ce", borderRadius: 5 },
      }],
    });
    const resize = () => {
      const width = container.current?.clientWidth ?? 0;
      chart.resize();
      const offset = Math.min(242, Math.floor(width * .41));
      chart.setOption({ grid: { left: offset }, yAxis: [{ axisLabel: { width: Math.max(0, offset - 12) } }] });
    };
    const observer = new ResizeObserver(resize);
    observer.observe(container.current);
    return () => { observer.disconnect(); chart.dispose(); };
  }, [visible, i18n]);
  if (!visible.length) return <div className="pm-empty">{i18n.t("noRatio")}</div>;
  return <div className="pm-ranking">
    <div className="pm-capacity-chart" ref={container} style={{ height: 32 + visible.length * 34 }}
      role="img" aria-label={visible.map(item => `${item.key} ${i18n.number(item.utilizationRatio * 100, 2)}%`).join(", ")} />
    <ul className="pm-meter-list">{visible.map(item => <li key={item.owner + ":" + item.key}>
      <span>{metricName(item.owner, i18n)} · {metricName(item.key, i18n)}</span><strong>{i18n.number(item.utilizationRatio * 100, 2)}%</strong>
      <meter aria-label={item.key} min={0} max={Math.max(1, visible[0].utilizationRatio)} value={item.utilizationRatio} />
    </li>)}</ul>
  </div>;
}
