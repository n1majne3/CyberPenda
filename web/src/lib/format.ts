import i18n from "@/lib/i18n";
function dateTimeFormatter() {
  return new Intl.DateTimeFormat(i18n.language, {
    dateStyle: "medium",
    timeStyle: "short",
  });
}

function compactDateTimeFormatter() {
  return new Intl.DateTimeFormat(i18n.language, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function clockTimeFormatter() {
  return new Intl.DateTimeFormat(i18n.language, {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

function relativeTimeFormatter() {
  return new Intl.RelativeTimeFormat(i18n.language, { numeric: "auto" });
}

const RELATIVE_TIME_DIVISIONS: { amount: number; unit: Intl.RelativeTimeFormatUnit }[] = [
  { amount: 60, unit: "second" },
  { amount: 60, unit: "minute" },
  { amount: 24, unit: "hour" },
  { amount: 7, unit: "day" },
  { amount: 4.34524, unit: "week" },
  { amount: 12, unit: "month" },
  { amount: Number.POSITIVE_INFINITY, unit: "year" },
];

function toDate(value: string | number | Date): Date {
  return value instanceof Date ? value : new Date(value);
}

function formatValidDate(formatter: Intl.DateTimeFormat, value: string | number | Date): string {
  const date = toDate(value);
  return Number.isNaN(date.getTime()) ? "" : formatter.format(date);
}

export function formatDateTime(value: string | number | Date): string {
  return formatValidDate(dateTimeFormatter(), value);
}

export function formatCompactDateTime(value: string | number | Date): string {
  return formatValidDate(compactDateTimeFormatter(), value);
}

export function formatClockTime(value: string | number | Date): string {
  return formatValidDate(clockTimeFormatter(), value);
}

export function formatRelativeTime(value: string | number | Date | undefined): string {
  if (value === undefined) return "";
  const time = toDate(value).getTime();
  if (Number.isNaN(time)) return "";
  let delta = (time - Date.now()) / 1000;
  for (const division of RELATIVE_TIME_DIVISIONS) {
    if (Math.abs(delta) < division.amount) {
      return relativeTimeFormatter().format(Math.round(delta), division.unit);
    }
    delta /= division.amount;
  }
  return "";
}
