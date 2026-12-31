import { api, onEvent } from "./api";
import { toUiError } from "./errors";
import type { Schedule, Status, StatusEvent } from "./types";
import { isBuiltin } from "./youtube";

// Global UI state.
export const ui = $state({
  loaded: false,
  connected: true,
  status: null as Status | null,
  // Local clock (ms), updated every second for the countdowns.
  now: Date.now(),
  view: "dashboard" as "dashboard" | "blocks" | "youtube" | "redirect" | "schedules",
  block: null as string | null, // block open in the editor
  startDialog: null as string | null,
  unlockDialog: null as string | null,
  // Locked schedule being removed through the typing challenge.
  scheduleUnlock: null as Schedule | null,
  // Bumped whenever schedules change, so every view that shows them (or
  // depends on them, like a block's "locked schedule" state) reloads.
  scheduleRev: 0,
});

export interface Toast {
  id: number;
  kind: "ok" | "error";
  text: string;
}
export const toasts = $state<Toast[]>([]);
let toastSeq = 0;

export function toast(text: string, kind: Toast["kind"] = "ok") {
  const id = ++toastSeq;
  toasts.push({ id, kind, text });
  setTimeout(() => dismiss(id), kind === "error" ? 7000 : 3500);
}

export function dismiss(id: number) {
  const i = toasts.findIndex((t) => t.id === id);
  if (i >= 0) toasts.splice(i, 1);
}

export function showError(e: unknown) {
  const err = toUiError(e);
  if (err.code === "unavailable") ui.connected = false;
  toast(err.message, "error");
}

function apply(ev: StatusEvent) {
  ui.loaded = true;
  ui.connected = ev.connected && !!ev.status;
  if (ev.status) ui.status = ev.status;
}

export async function refresh() {
  try {
    apply(await api.refresh());
  } catch (e) {
    showError(e);
  }
}

// run executes an action, shows errors and refreshes the status. Returns true on success.
export async function run(fn: () => Promise<unknown>, okText?: string): Promise<boolean> {
  try {
    await fn();
    if (okText) toast(okText);
    return true;
  } catch (e) {
    showError(e);
    return false;
  } finally {
    refresh();
  }
}

export function openBlock(name: string | null) {
  if (name && isBuiltin(name)) {
    // The built-in YouTube block is managed on the YouTube page.
    ui.view = "youtube";
    ui.block = null;
    return;
  }
  ui.view = "blocks";
  ui.block = name;
}

export function init() {
  onEvent<StatusEvent>("status", apply);
  onEvent<{ block: string }>("navigate", (d) => openBlock(d.block));
  onEvent<{ error: string }>("toast", (d) => {
    showError({ cause: d.error });
  });
  setInterval(() => (ui.now = Date.now()), 1000);
  refresh();
}
