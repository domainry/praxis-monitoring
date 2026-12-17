import { createColumnHelper, flexRender, getCoreRowModel, useReactTable } from "@tanstack/react-table";
import type { I18n } from "../i18n";
import type { Capacity } from "../project-client";
import { MetricName } from "./MetricName";
import { RowActions } from "./ui";
import { metricName, formatDuration, formatValue, reading, signalLabel } from "../presenters";

const column = createColumnHelper<Capacity>();

export function CapacityTable({ values, i18n, onInspect }: { values: Capacity[]; i18n: I18n; onInspect?: (value: Capacity) => void }) {
  const table = useReactTable({
    data: values,
    columns: [
      column.accessor("owner", { header: i18n.t("owner"), cell: (context) => <strong>{metricName(context.getValue(), i18n)}</strong> }),
      column.accessor("key", { header: i18n.t("signal"), cell: (context) => <MetricName name={context.getValue()} i18n={i18n} /> }),
      column.accessor("state", { header: i18n.t("state"), cell: (context) => <span className={`pm-status pm-status-${reading(context.row.original)}`}>{signalLabel(reading(context.row.original), i18n)}</span> }),
      column.accessor("current", { header: i18n.t("current"), cell: (context) => formatValue(context.getValue(), context.row.original.meta.unit, i18n) }),
      column.accessor("effectiveLimit", { header: i18n.t("limit"), cell: (context) => formatValue(context.getValue(), context.row.original.meta.unit, i18n) }),
      column.accessor("headroom", { header: i18n.t("headroom"), cell: (context) => formatValue(context.getValue(), context.row.original.meta.unit, i18n) }),
      column.accessor("exhaustionETASeconds", { header: i18n.t("horizon"), cell: (context) => formatDuration(context.getValue(), i18n) }),
    ],
    getCoreRowModel: getCoreRowModel(),
  });
  return <div className="pm-table-wrap" data-praxis-records><table className="pm-table"><thead>{table.getHeaderGroups().map((group) => <tr key={group.id}>{group.headers.map((header) => <th key={header.id} className={header.column.id === "actions" ? "pm-actions-col" : undefined}>{flexRender(header.column.columnDef.header, header.getContext())}</th>)}</tr>)}</thead><tbody>{table.getRowModel().rows.map((row) => <tr key={row.id} className={onInspect ? "pm-clickable-row" : undefined} onClick={onInspect ? () => onInspect(row.original) : undefined}>{row.getVisibleCells().map((cell) => <td key={cell.id} className={cell.column.id === "actions" ? "pm-actions-col" : undefined} data-label={String(cell.column.columnDef.header ?? "")}>{flexRender(cell.column.columnDef.cell, cell.getContext())}</td>)}</tr>)}</tbody></table></div>;
}
