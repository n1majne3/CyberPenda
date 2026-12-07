export const appLocales = ["en", "zh-CN"] as const;
export type AppLocale = (typeof appLocales)[number];

export function normalizeLocale(value: string | null | undefined): AppLocale | null {
  if (!value) return null;
  const normalized = value.trim().replace(/_/g, "-").toLowerCase();
  if (normalized === "en" || normalized.startsWith("en-")) return "en";
  if (normalized === "zh" || normalized.startsWith("zh-")) return "zh-CN";
  return null;
}

export function resolveInitialLocale(
  storedLocale: string | null | undefined,
  browserLocales: readonly (string | undefined)[],
): AppLocale {
  const stored = normalizeLocale(storedLocale);
  if (stored) return stored;
  for (const locale of browserLocales) {
    const resolved = normalizeLocale(locale);
    if (resolved) return resolved;
  }
  return "en";
}
