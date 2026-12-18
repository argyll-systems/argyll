import { useMemo } from "react";
import { createMs } from "enhanced-ms";
import de from "enhanced-ms/locales/de";
import en from "enhanced-ms/locales/en";
import fr from "enhanced-ms/locales/fr";
import it from "enhanced-ms/locales/it";
import { defaultLanguage, useLocale } from "@/app/store/i18nStore";

const DURATION_LANGUAGES = { de, en, fr, it } as const;
type DurationLanguage = keyof typeof DURATION_LANGUAGES;

const getLanguageKey = (locale: string): DurationLanguage => {
  const base = locale.split("-")[0]?.toLowerCase();
  if (base && Object.prototype.hasOwnProperty.call(DURATION_LANGUAGES, base)) {
    return base as DurationLanguage;
  }
  const fallback = Object.prototype.hasOwnProperty.call(
    DURATION_LANGUAGES,
    defaultLanguage
  )
    ? defaultLanguage
    : "en";
  return fallback as DurationLanguage;
};

export type DurationMs = ReturnType<typeof createMs>;

const ALL_UNITS = -1;

export const formatDuration = (ms: DurationMs, value: number): string =>
  value ? (ms(value) ?? "") : "";

export const useLocaleMs = (showAllUnits = true) => {
  const locale = useLocale();
  const languageKey = useMemo(() => getLanguageKey(locale), [locale]);
  const languageDefinition = DURATION_LANGUAGES[languageKey];
  const ms = useMemo(
    () =>
      createMs({
        language: languageDefinition,
        formatOptions: {
          unitLimit: showAllUnits ? ALL_UNITS : 1,
          includeMs: true,
        },
      }),
    [languageDefinition, showAllUnits]
  );
  return { languageDefinition, ms };
};
