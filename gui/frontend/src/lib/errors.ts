// UI messages for the API error codes (pkg/model.ErrorCode). The daemon's own
// messages are English too, but these are friendlier and more actionable; the
// raw daemon message is shown only for codes without an entry here.

const messages: Record<string, string> = {
  unavailable: "The Open Turkey service isn't running. Start it with: sudo systemctl start open-turkey",
  not_found: "That item no longer exists. The list has been refreshed.",
  already_exists: "A block with that name already exists.",
  already_active: "This block is already active.",
  not_active: "This block isn't active.",
  locked: "This block is locked. Use Unlock and complete the typing challenge.",
  not_locked: "This block isn't locked. You can stop it directly.",
  empty_block: "Add at least one website, app or YouTube rule before starting this block.",
  block_active: "Stop this block before deleting it.",
  unsafe_app_name:
    "That name can't be blocked: it's too short or would also match an essential system process (Open Turkey itself, your desktop, shell…). Use a more specific process name.",
  challenge_failed: "The challenge expired. A new one has been generated.",
  invalid: "Some of the values entered aren't valid.",
};

export interface UiError {
  code: string;
  message: string;
  raw: string;
}

// toUiError converts an error from a Go call (error.cause = {code, message}).
export function toUiError(e: unknown): UiError {
  let cause: any = (e as any)?.cause;
  if (typeof cause === "string") {
    try {
      cause = JSON.parse(cause);
    } catch {
      /* keep as string */
    }
  }
  const code: string = cause?.code ?? "internal";
  const raw: string = cause?.message ?? (e as any)?.message ?? String(e);
  return { code, raw, message: messages[code] ?? raw };
}
