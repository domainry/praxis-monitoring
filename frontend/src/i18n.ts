import type { SupportedLocale } from "./contracts";
import { enUS } from "./locales/en-US";
import { jaJP } from "./locales/ja-JP";
import type { MessageKey } from "./locales/types";
import { zhCN } from "./locales/zh-CN";

const catalogs: Record<SupportedLocale, Record<MessageKey, string>> = { "en-US": enUS, "zh-CN": zhCN, "ja-JP": jaJP };

export interface I18n {
  locale: SupportedLocale;
  t(key: MessageKey): string;
  date(value: string): string;
  number(value: number, maximumFractionDigits?: number): string;
}

export function createI18n(locale: string): I18n {
  const selected: SupportedLocale = locale === "zh-CN" || locale === "ja-JP" ? locale : "en-US";
  return {
    locale: selected,
    t: (key) => catalogs[selected][key],
    date: (value) => new Intl.DateTimeFormat(selected, { dateStyle: "medium", timeStyle: "short" }).format(new Date(value)),
    number: (value, maximumFractionDigits = 1) => new Intl.NumberFormat(selected, { maximumFractionDigits }).format(value),
  };
}
