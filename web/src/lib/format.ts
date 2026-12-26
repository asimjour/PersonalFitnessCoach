/** Date and time formatting using built-in Intl APIs (no external date library). */

export function formatDate(iso: string, timeZone?: string, locale = "en-US"): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return new Intl.DateTimeFormat(locale, {
    year: "numeric",
    month: "short",
    day: "numeric",
    timeZone: timeZone || undefined,
  }).format(date);
}

export function formatDateTime(iso: string, timeZone?: string, locale = "en-US"): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso;
  }
  return new Intl.DateTimeFormat(locale, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    timeZone: timeZone || undefined,
  }).format(date);
}

export function formatRelativeTime(
  targetIso: string,
  now: Date = new Date(),
  locale = "en-US",
  numeric: "auto" | "always" = "auto",
): string {
  const target = new Date(targetIso);
  if (Number.isNaN(target.getTime())) {
    return targetIso;
  }
  const diffSeconds = Math.round((target.getTime() - now.getTime()) / 1000);
  const absSeconds = Math.abs(diffSeconds);
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric });

  if (absSeconds < 60) {
    return rtf.format(diffSeconds, "second");
  }
  const diffMinutes = Math.round(diffSeconds / 60);
  if (Math.abs(diffMinutes) < 60) {
    return rtf.format(diffMinutes, "minute");
  }
  const diffHours = Math.round(diffSeconds / 3600);
  if (Math.abs(diffHours) < 24) {
    return rtf.format(diffHours, "hour");
  }
  const diffDays = Math.round(diffSeconds / 86400);
  return rtf.format(diffDays, "day");
}

/** Format video timestamp in milliseconds as m:ss.d (W-V5). */
export function formatVideoTimestamp(ms: number): string {
  const clamped = Math.max(0, Math.round(ms));
  const totalTenths = Math.round(clamped / 100);
  const tenths = totalTenths % 10;
  const totalSeconds = Math.floor(totalTenths / 10);
  const seconds = totalSeconds % 60;
  const minutes = Math.floor(totalSeconds / 60);
  return `${minutes}:${String(seconds).padStart(2, "0")}.${tenths}`;
}

/**
 * Convert a local date ("YYYY-MM-DD") and time ("HH:MM") in an IANA timezone
 * into a UTC ISO-8601 string using built-in Intl APIs (no external date library).
 */
export function zonedDateTimeToISO(dateStr: string, timeStr: string, timeZone: string): string {
  const [y, m, d] = dateStr.split("-").map(Number);
  const [hh, mm] = timeStr.split(":").map(Number);
  if (
    !y ||
    !m ||
    !d ||
    hh === undefined ||
    mm === undefined ||
    Number.isNaN(hh) ||
    Number.isNaN(mm)
  ) {
    throw new Error("Please enter a valid date and time.");
  }
  const desiredUtcMs = Date.UTC(y, m - 1, d, hh, mm, 0, 0);
  const fmt = new Intl.DateTimeFormat("en-US", {
    timeZone: timeZone || "UTC",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  });
  let guess = desiredUtcMs;
  for (let i = 0; i < 2; i += 1) {
    const parts = Object.fromEntries(
      fmt.formatToParts(new Date(guess)).map((p) => [p.type, p.value]),
    );
    const asUtcMs = Date.UTC(
      Number(parts.year),
      Number(parts.month) - 1,
      Number(parts.day),
      Number(parts.hour),
      Number(parts.minute),
      Number(parts.second),
    );
    guess += desiredUtcMs - asUtcMs;
  }
  return new Date(guess).toISOString();
}

/** Format a Date as "YYYY-MM-DD" in the given IANA timezone. */
export function formatDateInputValue(date: Date, timeZone: string): string {
  const fmt = new Intl.DateTimeFormat("en-CA", {
    timeZone: timeZone || "UTC",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  });
  return fmt.format(date);
}
