export type DateStyle = "iso" | "short" | "relative";

const pad = (n: number) => String(n).padStart(2, "0");

/** 2026-12-14 14:59 in local time. */
export function absolute(iso: string | null | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** 14:59 */
export function clock(iso: string | null | undefined): string {
  return absolute(iso).slice(11);
}

/** "3h 57m", "6d 23h", "12m", "<1m". */
export function until(iso: string | null | undefined, now: number): string {
  if (!iso) return "";
  const ms = new Date(iso).getTime() - now;
  if (ms <= 0) return "now";
  const mins = Math.floor(ms / 60000);
  if (mins < 1) return "<1m";
  const days = Math.floor(mins / 1440);
  const hours = Math.floor((mins % 1440) / 60);
  const rest = mins % 60;
  if (days > 0) return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
  if (hours > 0) return rest > 0 ? `${hours}h ${rest}m` : `${hours}h`;
  return `${rest}m`;
}

/**
 * The reset time in the chosen style.
 *   iso       2026-12-21 09:59
 *   short     14:59 today, 12-21 09:59 later
 *   relative  3h 57m
 */
export function resetText(iso: string | null | undefined, now: number, style: DateStyle): string {
  if (!iso) return "";
  if (style === "relative") return until(iso, now);
  const full = absolute(iso);
  if (style === "iso") return full;
  const d = new Date(iso);
  const today = new Date(now);
  const sameDay = d.toDateString() === today.toDateString();
  return sameDay ? full.slice(11) : full.slice(5);
}

/** The other two forms, for the tooltip. */
export function resetTitle(iso: string | null | undefined, now: number, style: DateStyle): string {
  if (!iso) return "";
  return style === "relative" ? `Resets ${absolute(iso)}` : `Resets in ${until(iso, now)}`;
}

/**
 * The reset time to show. A weekly or monthly window that has reset since
 * the numbers were read rolls on to its next reset: a month later for
 * monthly windows, windowSeconds later for weekly ones. A 5-hour window
 * starts again with the next request, so its time stays as it was. Same
 * rule as Limit.NextReset in internal/usage/model.go.
 */
export function nextReset(iso: string | null | undefined, window: string, windowSeconds: number, now: number): string | null {
  if (!iso) return null;
  const d = new Date(iso);
  if (d.getTime() > now || window === "five_hour" || windowSeconds <= 0) return iso;
  const monthly = window === "monthly";
  for (let i = 0; i < 400 && d.getTime() <= now; i++) {
    if (monthly) d.setMonth(d.getMonth() + 1);
    else d.setTime(d.getTime() + windowSeconds * 1000);
  }
  return d.toISOString();
}

/** Share of the window that has passed, 0..1, or null when unknown. */
export function elapsed(resetsAt: string | null | undefined, windowSeconds: number, now: number): number | null {
  if (!resetsAt || !windowSeconds) return null;
  const left = (new Date(resetsAt).getTime() - now) / 1000;
  return Math.min(1, Math.max(0, 1 - left / windowSeconds));
}

export function percent(p: number): string {
  return `${Math.floor(p)}%`;
}

export function money(amount: number, currency = "USD"): string {
  return new Intl.NumberFormat("en-US", { style: "currency", currency }).format(amount);
}
