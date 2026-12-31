// Mirrors pkg/model (Go) and pkg/apps.

export interface BlockSummary {
  name: string;
  siteCount: number;
  appCount: number;
  youtubeCount: number;
  active: boolean;
  locked: boolean;
  lockChars: number;
  expiresAt?: string;
  createdAt: string;
}

export interface Block extends BlockSummary {
  sites: string[];
  apps: string[];
  youtube: string[];
  // The block has a locked schedule: nothing can be removed from it, and it
  // can't be deleted, until that schedule is removed (typing challenge).
  scheduleLocked?: boolean;
}

// The YouTube filter running in the daemon (pkg/model.FilterStatus).
export interface FilterStatus {
  active: boolean;
  rules: string[];
  fullyBlocked?: boolean;
  error?: string;
}

// Where blocked websites lead (pkg/model.RedirectStatus).
export interface RedirectStatus {
  urls: string[];
  random: boolean;
  active: boolean;
  error?: string;
  // Links left out for now because an active block covers them.
  skipped: string[];
}

export interface Status {
  blocks: BlockSummary[];
  now: string;
  filter?: FilterStatus;
  redirect?: RedirectStatus;
}

export interface StatusEvent {
  connected: boolean;
  status?: Status;
  error?: string;
}

export interface StartRequest {
  lock: boolean;
  lockChars: number;
  durationSec: number;
}

export interface Challenge {
  id: string;
  text: string;
  length: number;
  expiresAt: string;
}

export interface UnlockResult {
  ok: boolean;
  position?: number;
  expected?: string;
  got?: string;
  typedLen: number;
  requiredLen: number;
}

export interface Schedule {
  id: number;
  block: string;
  days: number;
  startMin: number;
  endMin: number;
  locked: boolean;
  lockChars: number;
}

export interface App {
  process: string;
  label: string;
  icon?: string;
  source: "running" | "installed";
  detail?: string;
}
