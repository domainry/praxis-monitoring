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
  children: (items: T[]) => ReactNode;
}

export function SignalList<T extends { owner: string }>({ values, search, status, label, i18n, children }: SignalListProps<T>) {
  const [term, setTerm] = useState("");
  const [filter, setFilter] = useState("all");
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
  return <div className="pm-results" ref={region} tabIndex={-1}>
    <div className="pm-filters">
      <label><Search aria-hidden="true" size={16} />
        <Input type="search" aria-label={i18n.t("filterSearch")} placeholder={i18n.t("filterSearch")}
          value={term} onChange={event => setTerm(event.target.value)} />
      </label>
      {(owners.length > 1 || owner) && <Select aria-label={i18n.t("owner")} value={owner || "all"} onChange={event => setOwner(event.target.value === "all" ? "" : event.target.value)}>
        <SelectOption value="all">{i18n.t("allServices")}</SelectOption>
        {owners.map(key => <SelectOption key={key} value={key}>{metricName(key, i18n)}</SelectOption>)}
      </Select>}
      <Select aria-label={i18n.t("state")} value={filter} onChange={event => setFilter(event.target.value)}>
        <SelectOption value="all">{i18n.t("filtersAll")}</SelectOption>
        {[...statuses].map(state => <SelectOption key={state} value={state}>{label ? label(state) : signalLabel(state, i18n)}</SelectOption>)}
      </Select>
      {(term || owner || filter !== "all") && <Button variant="outline" onClick={() => { setTerm(""); setOwner(""); setFilter("all"); }}>{i18n.t("clearFilters")}</Button>}
      <span className="praxis-title"><span role="status">{i18n.number(matches.length, 0)} / {i18n.number(values.length, 0)}</span>{matches.length > 0 && <praxis-tip label={i18n.t("signal")} text={i18n.t("readingsHelp")} />}</span>
    </div>
    {matches.length ? children(matches) : <div className="pm-empty">{i18n.t("filterEmpty")}</div>}
  </div>;
}
