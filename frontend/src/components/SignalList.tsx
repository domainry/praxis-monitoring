import { Search } from "lucide-react";
import { useRef, useState, type ReactNode } from "react";
import type { I18n } from "../i18n";
import { metricName, signalLabel } from "../presenters";
import { Button, Input, Select, SelectOption } from "./ui";

interface SignalListProps<T> {
  values: T[];
  i18n: I18n;
  search: (value: T) => string;
  status: (value: T) => string;
  label?: (status: string) => string;
  paginate?: boolean;
  chart?: (matches: T[]) => ReactNode;
  children: (items: T[]) => ReactNode;
}

export function SignalList<T extends { owner: string }>({ values, search, status, label, paginate = true, i18n, chart, children }: SignalListProps<T>) {
  const [term, setTerm] = useState("");
  const [filter, setFilter] = useState("all");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const region = useRef<HTMLDivElement>(null);
  const query = term.trim().toLowerCase();
  const owners = [...new Set(values.map(item => item.owner))].sort();
  const [owner, setOwner] = useState("");
  const statuses = new Set(values.map(status));
  if (filter !== "all") statuses.add(filter);
  const matches = values.filter(item => {
    if (owner && owner !== item.owner) return false;
    if (filter !== "all" && filter !== status(item)) return false;
    if (!query) return true;
    const text = search(item);
    const names = text.split(" ").map(key => metricName(key, i18n));
    return [text, ...names, signalLabel(status(item), i18n)].join(" ").toLowerCase().includes(query);
  });

  if (!values.length) return children([]);
  const totalPages = Math.max(1, Math.ceil(matches.length / pageSize));
  const currentPage = Math.min(page, totalPages);
  const visible = paginate ? matches.slice((currentPage - 1) * pageSize, currentPage * pageSize) : matches;
  return <div className="pm-results" ref={region} tabIndex={-1}>
    <div className="pm-filters">
      <label><Search aria-hidden="true" size={16} />
        <Input type="search" aria-label={i18n.t("filterSearch")} placeholder={i18n.t("filterSearch")}
          value={term} onChange={event => { setTerm(event.target.value); setPage(1); }} />
      </label>
      {(owners.length > 1 || owner) && <Select aria-label={i18n.t("owner")} value={owner || "all"} onChange={event => { setOwner(event.target.value === "all" ? "" : event.target.value); setPage(1); }}>
        <SelectOption value="all">{i18n.t("allServices")}</SelectOption>
        {owners.map(key => <SelectOption key={key} value={key}>{metricName(key, i18n)}</SelectOption>)}
      </Select>}
      {(statuses.size > 1 || filter !== "all") && <Select aria-label={i18n.t("state")} value={filter} onChange={event => { setFilter(event.target.value); setPage(1); }}>
        <SelectOption value="all">{i18n.t("filtersAll")}</SelectOption>
        {[...statuses].map(state => <SelectOption key={state} value={state}>{label ? label(state) : signalLabel(state, i18n)}</SelectOption>)}
      </Select>}
      {(term || owner || filter !== "all") && <Button variant="outline" onClick={() => { setTerm(""); setOwner(""); setFilter("all"); setPage(1); }}>{i18n.t("clearFilters")}</Button>}
      <span className="praxis-title"><span role="status">{i18n.number(matches.length, 0)} / {i18n.number(values.length, 0)}</span>{matches.length > 0 && <praxis-tip label={i18n.t("signal")} text={i18n.t("readingsHelp")} />}</span>
    </div>
    {matches.length ? <>
      {chart?.(matches)}
      {children(visible)}
      {paginate && matches.length > 10 && <footer className="pm-pagination">
        <span>{i18n.t("pageSummary", { start: i18n.number((currentPage - 1) * pageSize + 1, 0), end: i18n.number(Math.min(currentPage * pageSize, matches.length), 0), total: i18n.number(matches.length, 0) })}</span>
        <div className="pm-pagination__controls">
          <label>
            <span>{i18n.t("rowsPerPage")}</span>
            <Select aria-label={i18n.t("rowsPerPage")} value={String(pageSize)} onChange={event => { setPageSize(Number(event.target.value)); setPage(1); }}>
              <SelectOption value="10">10</SelectOption>
              <SelectOption value="20">20</SelectOption>
              <SelectOption value="50">50</SelectOption>
              <SelectOption value="100">100</SelectOption>
            </Select>
          </label>
          <Button variant="outline" disabled={currentPage <= 1} onClick={() => setPage(value => Math.max(1, value - 1))}>{i18n.t("previousPage")}</Button>
          <span>{i18n.t("pageNumber", { page: currentPage, pages: totalPages })}</span>
          <Button variant="outline" disabled={currentPage >= totalPages} onClick={() => setPage(value => Math.min(totalPages, value + 1))}>{i18n.t("nextPage")}</Button>
        </div>
      </footer>}
    </> : <div className="pm-empty">{i18n.t("filterEmpty")}</div>}
  </div>;
}
