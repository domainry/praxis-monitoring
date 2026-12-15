import type { SupportedLocale } from "./contracts";
import { enUS } from "./locales/en-US";
import { jaJP } from "./locales/ja-JP";
import type { MessageKey } from "./locales/types";
import { zhCN } from "./locales/zh-CN";

const catalogs: Record<SupportedLocale, Record<MessageKey, string>> = { "en-US": enUS, "zh-CN": zhCN, "ja-JP": jaJP };

export interface I18n {
  locale: SupportedLocale;
  t(key: MessageKey, params?: Record<string, string | number>): string;
  lookup(key: string): string | undefined;
  date(value: string): string;
  number(value: number, maximumFractionDigits?: number): string;
}

export function createI18n(locale: string): I18n {
  const selected: SupportedLocale = locale === "zh-CN" || locale === "ja-JP" ? locale : "en-US";
  return {
    locale: selected,
    t: (key, params) => {
      let result = catalogs[selected][key];
      if (params) {
        for (const [name, value] of Object.entries(params)) {
          result = result.replaceAll(`{${name}}`, String(value));
        }
      }
      return result;
    },
    lookup: (key) => Object.hasOwn(catalogs[selected], key) ? catalogs[selected][key as MessageKey] : undefined,
    date: (value) => new Intl.DateTimeFormat(selected, { dateStyle: "medium", timeStyle: "short" }).format(new Date(value)),
    number: (value, maximumFractionDigits = 1) => new Intl.NumberFormat(selected, { maximumFractionDigits }).format(value),
  };
}
