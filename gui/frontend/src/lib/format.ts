// Formatação de datas, durações e dias da semana.

export const DAY_LABELS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
export const WEEKDAYS = 0b0011111;
export const WEEKEND = 0b1100000;
export const ALL_DAYS = 0b1111111;

export function formatDays(mask: number): string {
  if ((mask & ALL_DAYS) === ALL_DAYS) return "Every day";
  if (mask === WEEKDAYS) return "Weekdays";
  if (mask === WEEKEND) return "Weekends";
  return DAY_LABELS.filter((_, i) => mask & (1 << i)).join(", ");
}

export function formatClock(min: number): string {
  const h = Math.floor(min / 60);
  const m = min % 60;
  return `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}`;
}

export function parseClock(s: string): number | null {
  const m = /^(\d{1,2}):(\d{2})$/.exec(s.trim());
  if (!m) return null;
  const h = Number(m[1]);
  const min = Number(m[2]);
  if (h > 23 || min > 59) return null;
  return h * 60 + min;
}

// formatRemaining: "1:05:09", "4:59", "0:07".
export function formatRemaining(ms: number): string {
  if (ms < 0) ms = 0;
  const total = Math.floor(ms / 1000);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const mm = h > 0 ? String(m).padStart(2, "0") : String(m);
  return `${h > 0 ? h + ":" : ""}${mm}:${String(s).padStart(2, "0")}`;
}

export function formatTime(iso: string): string {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

export function formatDuration(sec: number): string {
  if (sec <= 0) return "until stopped";
  const h = Math.floor(sec / 3600);
  const m = Math.round((sec % 3600) / 60);
  if (h && m) return `${h} h ${m} min`;
  if (h) return `${h} h`;
  return `${m} min`;
}

// splitItems separa uma entrada livre ("a.com, b.com\nc.com") em itens.
export function splitItems(s: string): string[] {
  return s.split(/[\s,;]+/).map((x) => x.trim()).filter(Boolean);
}
