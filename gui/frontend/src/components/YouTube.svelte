<script lang="ts">
  import { ui, run, showError, openBlock } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import type { Block } from "../lib/types";
  import { YOUTUBE_BLOCK, isBuiltin, youtubeLabel } from "../lib/youtube";
  import { formatRemaining, formatTime } from "../lib/format";
  import YouTubeRules from "./YouTubeRules.svelte";
  import Schedules from "./Schedules.svelte";

  const filter = $derived(ui.status?.filter);
  const summary = $derived(ui.status?.blocks.find((b) => b.name === YOUTUBE_BLOCK));
  // Regular blocks that also hide parts of YouTube (set on their own page).
  const others = $derived(
    (ui.status?.blocks ?? []).filter((b) => !isBuiltin(b.name) && b.youtubeCount > 0),
  );
  const sig = $derived(
    summary ? `${summary.youtubeCount}|${summary.active}|${summary.locked}|${summary.expiresAt}|${ui.scheduleRev}` : "",
  );

  let block = $state<Block | null>(null);

  async function load() {
    try {
      block = await api.getBlock(YOUTUBE_BLOCK);
    } catch (e) {
      showError(e);
    }
  }

  $effect(() => {
    sig; // reload when it changes (here, from the CLI, the tray or a schedule)
    if (summary) load();
  });

  const left = $derived(block?.expiresAt ? new Date(block.expiresAt).getTime() - ui.now : null);
</script>

<div class="page">
  <header>
    <h1>YouTube</h1>
    <p class="dim">
      Hide the parts of YouTube built to keep you watching, in every browser and without an extension.
      Search and the videos you look for keep working.
    </p>
  </header>

  <div class="status card" class:on={filter?.active} class:err={!!filter?.error}>
    {#if !ui.connected}
      <span class="badge badge-locked"><span class="dot"></span>Service offline</span>
      <span class="dim">The filter runs inside the Open Turkey service.</span>
    {:else if !filter || !summary}
      <span class="badge"><span class="dot"></span>Unavailable</span>
      <span class="dim">The running service is too old for this page. Run <code>./install.sh --with-gui</code> to update it.</span>
    {:else if filter.error}
      <span class="badge badge-locked"><span class="dot"></span>Couldn't start</span>
      <span class="dim">{filter.error}</span>
    {:else if filter.active}
      <span class="badge badge-active"><span class="dot"></span>Filtering</span>
      <span class="dim">Hiding {filter.rules.map(youtubeLabel).join(", ")}.</span>
    {:else if filter.fullyBlocked}
      <span class="badge badge-active"><span class="dot"></span>Blocked</span>
      <span class="dim">An active block lists youtube.com as a website, so YouTube is blocked outright.</span>
    {:else}
      <span class="badge"><span class="dot"></span>Off</span>
      <span class="dim">Nothing is hidden on YouTube right now.</span>
    {/if}
  </div>

  {#if block}
    <section class="card main" class:active={block.active} class:locked={block.locked}>
      <div class="sec-head">
        <div class="title">
          <h2>YouTube blocker</h2>
          {#if block.locked}
            <span class="badge badge-locked"><span class="dot"></span>Locked · {block.lockChars} chars</span>
          {:else if block.active}
            <span class="badge badge-active"><span class="dot"></span>On</span>
          {:else}
            <span class="badge">Off</span>
          {/if}
        </div>
        <div class="actions">
          {#if !block.active}
            <button class="btn btn-primary" disabled={block.youtube.length === 0} onclick={() => (ui.startDialog = YOUTUBE_BLOCK)}>
              Start…
            </button>
          {:else if block.locked}
            <button class="btn btn-danger" onclick={() => (ui.unlockDialog = YOUTUBE_BLOCK)}>Unlock…</button>
          {:else}
            <button class="btn" onclick={() => run(() => api.stop(YOUTUBE_BLOCK), "YouTube blocker stopped")}>Stop</button>
          {/if}
        </div>
      </div>

      {#if block.active}
        <p class="state" class:locked={block.locked}>
          {#if left !== null}
            <span class="mono big">{formatRemaining(left)}</span>
            <span class="dim">left · ends at {formatTime(block.expiresAt!)}</span>
          {:else if block.locked}
            <span class="dim">On until you type the unlock challenge. There is no time limit.</span>
          {:else}
            <span class="dim">On until you stop it.</span>
          {/if}
        </p>
      {:else if block.youtube.length === 0}
        <p class="dim">Pick what to hide, then start it. Lock it to make switching it off take a long typing challenge.</p>
      {/if}

      <YouTubeRules {block} onchange={load} />
    </section>

    <section class="card">
      <div class="sec-head">
        <div>
          <h2>Schedule</h2>
          <p class="faint small">Switch the YouTube blocker on automatically, for example every weekday during work hours.</p>
        </div>
      </div>
      {#if block.youtube.length === 0}
        <p class="faint small">Pick at least one thing to hide first.</p>
      {:else}
        <Schedules only={YOUTUBE_BLOCK} />
      {/if}
    </section>
  {/if}

  {#if others.length}
    <div class="others">
      <span class="faint">Also hiding YouTube parts while active:</span>
      {#each others as b (b.name)}
        <button class="chip" onclick={() => openBlock(b.name)}>
          {b.name} <span class="n">▶ {b.youtubeCount}</span>
          {#if b.active}<span class="live" title="Active"></span>{/if}
        </button>
      {/each}
    </div>
  {/if}

  <details class="how">
    <summary class="dim">How it works</summary>
    <ul class="dim">
      <li>
        While the YouTube blocker (or a block with YouTube rules) is on, the Open Turkey service routes youtube.com
        through a small local filter that hides what you picked. Firefox, Chrome, Chromium and Brave are covered,
        with no extension.
      </li>
      <li>
        Locked, it can't be stopped and nothing can be switched off until its time runs out or you type the unlock
        challenge. Started with no time limit, the challenge is the only way out.
      </li>
      <li>
        Browsers trust the filter through a temporary certificate that is limited to youtube.com and only exists
        while the filter is on. Nothing is written to your browser profiles.
      </li>
      <li>
        When it switches off, open YouTube tabs return to normal within about a second. When it switches on, reload
        YouTube tabs that were already open.
      </li>
      <li>Snap and Flatpak browsers can't use the filter and will show a certificate error on YouTube instead.</li>
    </ul>
  </details>
</div>

<style>
  .page {
    padding: 28px;
    max-width: 960px;
    display: flex;
    flex-direction: column;
    gap: 16px;
  }
  header p {
    margin-top: 4px;
  }
  .status {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 10px;
    padding: 12px 14px;
  }
  .status.on {
    border-color: color-mix(in srgb, var(--accent) 55%, var(--border));
    background: var(--accent-soft);
  }
  .status.err {
    border-color: var(--danger);
    background: var(--danger-soft);
  }
  .status code {
    font-family: var(--mono);
    font-size: 12.5px;
    user-select: text;
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 16px;
  }
  .main.active {
    border-color: color-mix(in srgb, var(--accent) 55%, var(--border));
  }
  .main.locked {
    border-color: color-mix(in srgb, var(--danger) 55%, var(--border));
  }
  .sec-head {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    gap: 12px;
  }
  .title,
  .actions {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .state {
    display: flex;
    align-items: baseline;
    gap: 10px;
    padding: 10px 12px;
    border-radius: 8px;
    background: var(--accent-soft);
  }
  .state.locked {
    background: var(--danger-soft);
  }
  .big {
    font-size: 20px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .small {
    font-size: 12.5px;
    margin-top: 2px;
  }
  .others {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .n {
    font-size: 11.5px;
    opacity: 0.75;
  }
  .live {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--ok);
  }
  .how summary {
    cursor: pointer;
  }
  .how ul {
    margin: 8px 0 0;
    padding-left: 20px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-size: 13px;
  }
</style>
