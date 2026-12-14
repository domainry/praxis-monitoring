import { createColumnHelper, flexRender, getCoreRowModel, useReactTable } from "@tanstack/react-table";
import type { I18n } from "../i18n";
import type { Capacity } from "../project-client";
import { formatDuration, formatValue } from "../presenters";

const column = createColumnHelper<Capacity>();

export function CapacityTable({ values, i18n }: { values: Capacity[]; i18n: I18n }) {
  const table = useReactTable({
    data: values,
    columns: [
      column.accessor("owner", { header: i18n.t("owner"), cell: (context) => <strong>{context.getValue()}</strong> }),
      column.accessor("key", { header: i18n.t("signal"), cell: (context) => <code>{context.getValue()}</code> }),
      column.accessor("state", { header: i18n.t("state"), cell: (context) => <span className={`pm-status pm-status-${context.getValue()}`}>{context.getValue()}</span> }),
      column.accessor("current", { header: i18n.t("current"), cell: (context) => formatValue(context.getValue(), context.row.original.meta.unit, i18n) }),
      column.accessor("effectiveLimit", { header: i18n.t("limit"), cell: (context) => formatValue(context.getValue(), context.row.original.meta.unit, i18n) }),
      column.accessor("headroom", { header: i18n.t("headroom"), cell: (context) => formatValue(context.getValue(), context.row.original.meta.unit, i18n) }),
      column.accessor("exhaustionETASeconds", { header: i18n.t("horizon"), cell: (context) => formatDuration(context.getValue(), i18n) }),
    ],
    getCoreRowModel: getCoreRowModel(),
  });
  return <div className="pm-table-wrap"><table className="pm-table"><thead>{table.getHeaderGroups().map((group) => <tr key={group.id}>{group.headers.map((header) => <th key={header.id}>{flexRender(header.column.columnDef.header, header.getContext())}</th>)}</tr>)}</thead><tbody>{table.getRowModel().rows.map((row) => <tr key={row.id}>{row.getVisibleCells().map((cell) => <td key={cell.id} data-label={String(cell.column.columnDef.header ?? "")}>{flexRender(cell.column.columnDef.cell, cell.getContext())}</td>)}</tr>)}</tbody></table></div>;
}
