import { Call, Events } from "/wails/runtime.js";
import type {
  App, Block, Challenge, Schedule, StartRequest, StatusEvent, UnlockResult,
} from "./types";

// Each method of the Go "GUI" service (gui/service.go) is available as
// "main.GUI.<Method>".
function call<T>(method: string, ...args: unknown[]): Promise<T> {
  return Call.ByName(`main.GUI.${method}`, ...args) as Promise<T>;
}

export const api = {
  refresh: () => call<StatusEvent>("Refresh"),
  getBlock: (name: string) => call<Block>("GetBlock", name),
  createBlock: (name: string) => call<void>("CreateBlock", name),
  removeBlock: (name: string) => call<void>("RemoveBlock", name),
  addSites: (name: string, items: string[]) => call<void>("AddSites", name, items),
  removeSites: (name: string, items: string[]) => call<void>("RemoveSites", name, items),
  addApps: (name: string, items: string[]) => call<void>("AddApps", name, items),
  removeApps: (name: string, items: string[]) => call<void>("RemoveApps", name, items),
  addYouTube: (name: string, rules: string[]) => call<void>("AddYouTube", name, rules),
  removeYouTube: (name: string, rules: string[]) => call<void>("RemoveYouTube", name, rules),
  addRedirectURLs: (urls: string[]) => call<void>("AddRedirectURLs", urls),
  removeRedirectURLs: (urls: string[]) => call<void>("RemoveRedirectURLs", urls),
  setRedirectRandom: (random: boolean) => call<void>("SetRedirectRandom", random),
  start: (name: string, opts: StartRequest) => call<void>("Start", name, opts),
  stop: (name: string) => call<void>("Stop", name),
  newChallenge: (name: string) => call<Challenge>("NewChallenge", name),
  unlock: (name: string, id: string, input: string) => call<UnlockResult>("Unlock", name, id, input),
  schedules: () => call<Schedule[] | null>("Schedules").then((s) => s ?? []),
  createSchedule: (s: Omit<Schedule, "id">) => call<Schedule>("CreateSchedule", { id: 0, ...s }),
  deleteSchedule: (id: number) => call<void>("DeleteSchedule", id),
  newScheduleChallenge: (id: number) => call<Challenge>("NewScheduleChallenge", id),
  unlockSchedule: (id: number, challengeId: string, input: string) =>
    call<UnlockResult>("UnlockSchedule", id, challengeId, input),
  runningApps: () => call<App[] | null>("RunningApps").then((a) => a ?? []),
  installedApps: () => call<App[] | null>("InstalledApps").then((a) => a ?? []),
  quit: () => call<void>("Quit"),
};

export function onEvent<T>(name: string, cb: (data: T) => void): () => void {
  return Events.On(name, (ev) => cb(ev.data as T));
}
