import { useTranslation } from "react-i18next";
import { setLocale } from "@/lib/i18n";
import { normalizeLocale, type AppLocale } from "@/lib/i18n/locale";

export function LanguageSwitcher() {
  const { t, i18n } = useTranslation();
  const locale = normalizeLocale(i18n.language) ?? "en";

  return (
    <label className="flex items-center">
      <span className="sr-only">{t("language.label")}</span>
      <select
        aria-label={t("language.label")}
        value={locale}
        onChange={(event) => void setLocale(event.target.value as AppLocale)}
        className="h-8 rounded-md border border-border bg-background px-2 text-xs text-muted-foreground shadow-sm transition-colors hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background"
      >
        <option value="en">{t("language.english")}</option>
        <option value="zh-CN">{t("language.chinese")}</option>
      </select>
    </label>
  );
}
