<script lang="ts">
  import { displayName } from "../lib/youtube";
  import { onMount } from "svelte";
  // Bundled: a font made to tell similar characters apart (0 O o, 1 l I).
  import "@fontsource/atkinson-hyperlegible-mono/latin-500.css";
  import Modal from "./Modal.svelte";
  import { api } from "../lib/api";
  import { ui, refresh, showError, toast } from "../lib/state.svelte";
  import { toUiError } from "../lib/errors";
  import { formatClock, formatDays, formatRemaining } from "../lib/format";
  import type { Challenge, Schedule, UnlockResult } from "../lib/types";

  // Either a locked block (name) to unlock and stop, or a locked schedule to remove.
  let { name = "", schedule = null, onclose }: { name?: string; schedule?: Schedule | null; onclose: () => void } =
    $props();

  const title = $derived(
    schedule ? `Remove locked schedule for “${displayName(schedule.block)}”` : `Unlock “${displayName(name)}”`,
  );
  const subtitle = $derived(
    schedule
      ? `${formatDays(schedule.days)}, ${formatClock(schedule.startMin)}–${formatClock(schedule.endMin)}. Type the text below exactly to remove it. Do you really want to?`
      : "Type the text below exactly. Take a breath — do you really need this now?",
  );

  let challenge = $state<Challenge | null>(null);
  let input = $state("");
  let failure = $state<UnlockResult | null>(null);
  let busy = $state(false);
  let canvas = $state<HTMLCanvasElement | null>(null);
  let boxWidth = $state(560); // width available for the challenge (bind:clientWidth)
  let textarea = $state<HTMLTextAreaElement | null>(null);
  let attempts = $state(0);

  async function load() {
    try {
      challenge = schedule ? await api.newScheduleChallenge(schedule.id) : await api.newChallenge(name);
      input = "";
      queueMicrotask(() => textarea?.focus());
    } catch (e) {
      showError(e);
      onclose();
    }
  }

  onMount(load);

  const FONT = 20;
  const FONT_CSS = `500 ${FONT}px "Atkinson Hyperlegible Mono"`;
  // A canvas doesn't redraw when a font arrives, so wait for it before drawing
  // (and draw with the fallback if it can't be loaded).
  let fontReady = $state(false);
  onMount(() => {
    document.fonts.load(FONT_CSS).catch(() => {}).finally(() => (fontReady = true));
  });

  const expiresIn = $derived(challenge ? new Date(challenge.expiresAt).getTime() - ui.now : 0);

  // Draw the challenge on a <canvas> so the text can't be selected or copied.
  // An underline marks the current position (without revealing whether the input is correct).
  $effect(() => {
    if (!canvas || !challenge || !fontReady) return;
    const text = challenge.text;
    const pos = input.length;
    const css = getComputedStyle(document.documentElement);
    const fg = css.getPropertyValue("--text").trim();
    const faint = css.getPropertyValue("--text-faint").trim();
    const accent = css.getPropertyValue("--accent").trim();
    const mono = css.getPropertyValue("--mono").trim();

    const dpr = window.devicePixelRatio || 1;
    const font = FONT;
    const lh = 32;
    const ctx = canvas.getContext("2d")!;
    ctx.font = `${FONT_CSS}, ${mono}`;
    const cw = ctx.measureText("M").width + 1.5;
    // How many characters fit per line in the available width.
    const PER_LINE = Math.max(10, Math.min(text.length, Math.floor((boxWidth - 24 - 8) / cw)));
    const lines = Math.ceil(text.length / PER_LINE);
    const w = Math.ceil(cw * PER_LINE + 8);
    const h = lines * lh + 8;

    canvas.width = w * dpr;
    canvas.height = h * dpr;
    canvas.style.width = `${w}px`;
    canvas.style.height = `${h}px`;
    ctx.scale(dpr, dpr);
    ctx.font = `${FONT_CSS}, ${mono}`;
    ctx.textBaseline = "middle";

    for (let i = 0; i < text.length; i++) {
      const col = i % PER_LINE;
      const row = Math.floor(i / PER_LINE);
      const x = 4 + col * cw;
      const y = 4 + row * lh + lh / 2;
      ctx.fillStyle = i < pos ? faint : fg;
      ctx.fillText(text[i], x, y);
      if (i === pos) {
        ctx.fillStyle = accent;
        ctx.fillRect(x - 1, y + font / 2 + 2, cw - 1, 2.5);
      }
    }
  });

  // Paste, drag-and-drop and Linux middle-click paste are blocked.
  function blockPaste(e: Event) {
    e.preventDefault();
    toast("Pasting is disabled — type the text.", "error");
  }
  function onbeforeinput(e: InputEvent) {
    if (e.inputType === "insertFromPaste" || e.inputType === "insertFromDrop" || e.inputType === "insertFromYank") {
      e.preventDefault();
    }
    if (e.inputType === "insertLineBreak" || e.inputType === "insertParagraph") {
      e.preventDefault();
    }
  }
  function onkeydown(e: KeyboardEvent) {
    if (e.key === "Enter") {
      e.preventDefault();
      submit();
    }
  }

  async function submit() {
    if (!challenge || busy || !input) return;
    busy = true;
    try {
      const res = schedule
        ? await api.unlockSchedule(schedule.id, challenge.id, input)
        : await api.unlock(name, challenge.id, input);
      attempts++;
      if (res.ok) {
        toast(schedule ? "Locked schedule removed" : `Unlocked and stopped “${displayName(name)}”`);
        if (schedule) ui.scheduleRev++;
        refresh();
        onclose();
        return;
      }
      failure = res;
      await load(); // challenges are single-use
    } catch (e) {
      const err = toUiError(e);
      if (err.code === "challenge_failed") {
        toast(err.message, "error");
        await load();
      } else {
        showError(e);
        onclose();
      }
    } finally {
      busy = false;
    }
  }
</script>

<Modal {title} {subtitle} width={640} {onclose}>
  {#if failure}
    <div class="fail">
      {#if failure.position}
        Wrong character at position {failure.position}: expected <code>{failure.expected}</code>, typed <code>{failure.got}</code>.
      {:else if failure.typedLen < failure.requiredLen}
        Too short: you typed {failure.typedLen} of {failure.requiredLen} characters.
      {:else}
        Too long: you typed {failure.typedLen} characters, {failure.requiredLen} required.
      {/if}
      A new text has been generated.
    </div>
  {/if}

  {#if challenge}
    <div class="challenge" bind:clientWidth={boxWidth}>
      <canvas bind:this={canvas} aria-label="Unlock challenge text"></canvas>
    </div>
    <textarea
      bind:this={textarea}
      bind:value={input}
      class="input typed"
      rows="4"
      placeholder="Start typing…"
      autocomplete="off"
      autocapitalize="off"
      spellcheck="false"
      onpaste={blockPaste}
      ondrop={blockPaste}
      oncontextmenu={(e) => e.preventDefault()}
      {onbeforeinput}
      {onkeydown}
    ></textarea>
    <div class="meta faint">
      <span>{input.length} / {challenge.length} characters</span>
      <span>Expires in {formatRemaining(expiresIn)}{attempts ? ` · ${attempts} failed ${attempts === 1 ? "attempt" : "attempts"}` : ""}</span>
    </div>
  {:else}
    <p class="faint">Generating challenge…</p>
  {/if}

  {#snippet footer()}
    <button class="btn btn-ghost" onclick={onclose}>Keep blocking</button>
    <button class="btn btn-danger" disabled={!challenge || busy || input.length === 0} onclick={submit}>
      {schedule ? "Remove schedule" : "Unlock"}
    </button>
  {/snippet}
</Modal>

<style>
  .challenge {
    padding: 12px;
    margin-bottom: 12px;
    border-radius: var(--radius-sm);
    background: var(--bg);
    border: 1px solid var(--border);
    overflow: hidden;
  }
  canvas {
    display: block;
  }
  .typed,
  .fail code {
    font-family: "Atkinson Hyperlegible Mono", var(--mono);
    font-weight: 500;
  }
  textarea {
    width: 100%;
    font-size: 18px;
    letter-spacing: 0.02em;
  }
  .meta {
    display: flex;
    justify-content: space-between;
    margin-top: 8px;
    font-size: 12.5px;
    font-variant-numeric: tabular-nums;
  }
  .fail {
    padding: 10px 12px;
    margin-bottom: 12px;
    border-radius: var(--radius-sm);
    background: var(--danger-soft);
    border: 1px solid var(--danger);
    font-size: 13px;
  }
  code {
    font-size: 16px;
    padding: 0 4px;
    border-radius: 4px;
    background: var(--bg-elev-2);
  }
</style>
