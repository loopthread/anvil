export function formatBytes(n?: number | null): string {
  if (!n || n <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const i = Math.min(Math.floor(Math.log(n) / Math.log(1024)), units.length - 1);
  const v = n / Math.pow(1024, i);
  const text = i === 0 || v >= 100 ? String(Math.round(v)) : v.toFixed(1).replace(/\.0$/, "");
  return `${text} ${units[i]}`;
}

export function formatCount(n?: number | null): string {
  if (!n || n <= 0) return "0";
  if (n < 1000) return String(n);
  if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0)}k`;
  return `${(n / 1_000_000).toFixed(1)}M`;
}

function parseDate(value?: string | number | Date | null): Date | null {
  if (value == null || value === "") return null;
  const d = value instanceof Date ? value : new Date(value);
  return isNaN(d.getTime()) ? null : d;
}

export function formatDate(value?: string | number | Date | null): string {
  const d = parseDate(value);
  return d
    ? d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })
    : "—";
}

export function timeAgo(value?: string | number | Date | null): string {
  const d = parseDate(value);
  if (!d) return "";
  const s = Math.max(0, Math.round((Date.now() - d.getTime()) / 1000));
  if (s < 45) return "just now";
  const mins = Math.floor(s / 60);
  if (mins < 60) return `${Math.max(1, mins)}m ago`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days}d ago`;
  return d.toLocaleDateString();
}

export function formatDuration(startedAt?: string | number | Date | null): string {
  const d = parseDate(startedAt);
  if (!d) return "";
  const s = Math.max(0, Math.round((Date.now() - d.getTime()) / 1000));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${sec}s`;
  return `${sec}s`;
}

/** Format a remaining-time estimate, e.g. "ETA 1m 20s". */
export function formatEta(seconds?: number | null): string {
  if (!seconds || seconds <= 0 || !isFinite(seconds)) return "";
  const s = Math.round(seconds);
  if (s < 60) return `ETA ${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `ETA ${m}m ${s % 60}s`;
  const h = Math.floor(m / 60);
  return `ETA ${h}h ${m % 60}m`;
}

/** Classify a Minecraft log line for colouring. */
export function logLevel(line: string): "error" | "warn" | "info" | "debug" {
  const l = line.toUpperCase();
  if (l.includes("ERROR") || l.includes("SEVERE") || l.includes("EXCEPTION")) return "error";
  if (l.includes("WARN")) return "warn";
  if (l.includes("INFO")) return "info";
  return "debug";
}
