import { BarChart } from "echarts/charts";
import { GridComponent, TooltipComponent } from "echarts/components";
import * as echarts from "echarts/core";
import { CanvasRenderer } from "echarts/renderers";
import { useEffect, useRef } from "react";
import type { Capacity } from "../project-client";

echarts.use([BarChart, GridComponent, TooltipComponent, CanvasRenderer]);

export function CapacityChart({ values }: { values: Capacity[] }) {
  const container = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!container.current) return;
    const chart = echarts.init(container.current, undefined, { renderer: "canvas" });
    const visible = values.filter((value) => value.utilizationRatio !== undefined).slice(0, 8);
    chart.setOption({
      animationDuration: 160,
      grid: { left: 146, right: 28, top: 8, bottom: 24 },
      tooltip: { trigger: "axis", valueFormatter: (value: unknown) => `${Number(value).toFixed(1)}%` },
      xAxis: { type: "value", min: 0, max: 100, axisLabel: { formatter: "{value}%", color: "#62676F" }, splitLine: { lineStyle: { color: "#E7E9ED" } } },
      yAxis: { type: "category", data: visible.map((value) => `${value.owner} · ${value.key}`), axisLabel: { color: "#34383E", overflow: "truncate", width: 132 }, axisTick: { show: false }, axisLine: { show: false } },
      series: [{ type: "bar", data: visible.map((value) => Math.min(100, (value.utilizationRatio ?? 0) * 100)), barWidth: 12, itemStyle: { color: "#4F6FAF", borderRadius: [0, 3, 3, 0] } }],
    });
    const observer = new ResizeObserver(() => chart.resize());
    observer.observe(container.current);
    return () => { observer.disconnect(); chart.dispose(); };
  }, [values]);
  return <div className="pm-capacity-chart" ref={container} role="img" aria-label="Capacity utilization comparison" />;
}
