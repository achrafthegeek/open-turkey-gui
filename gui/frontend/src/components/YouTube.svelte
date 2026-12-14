<script lang="ts">
  import { ui, showError, openBlock } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import type { Block } from "../lib/types";
  import { youtubeLabel } from "../lib/youtube";
  import YouTubeRules from "./YouTubeRules.svelte";

  const blocks = $derived(
    [...(ui.status?.blocks ?? [])].sort(
      (a, b) =>
        Number(b.youtubeCount > 0) - Number(a.youtubeCount > 0) ||
        Number(b.active) - Number(a.active) ||
        a.name.localeCompare(b.name),
    ),
  );
  const filter = $derived(ui.status?.filter);

  // Selected block: remembered while the app runs; defaults to the first one
  // (blocks with YouTube rules come first).
  const selected = $derived(
    blocks.find((b) => b.name === ui.youtubeBlock)?.name ?? blocks[0]?.name ?? null,
  );
  const summary = $derived(blocks.find((b) => b.name === selected));
  const sig = $derived(
    summary ? `${summary.name}|${summary.youtubeCount}|${summary.siteCount}|${summary.active}|${summary.locked}` : "",
  );

  let block = $state<Block | null>(null);

  async function load() {
    if (!selected) {
      block = null;
      return;
    }
    try {
      block = await api.getBlock(selected);
    } catch (e) {
      showError(e);
    }
  }

  $effect(() => {
    sig; // reload when the block changes (here, from the CLI or the tray)
    load();
  });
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
    {:else if !filter}
      <span class="badge"><span class="dot"></span>Unavailable</span>
      <span class="dim">The running service is too old for the YouTube filter. Run <code>./install.sh --with-gui</code> to update it.</span>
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
      <span class="dim">Turns on when a block with YouTube rules is active.</span>
    {/if}
  </div>

  {#if blocks.length === 0}
    <div class="empty card">
      <h2>Create a block first</h2>
      <p class="dim">YouTube rules belong to a block, like websites and apps, and apply while the block is active.</p>
      <button class="btn btn-primary" onclick={() => openBlock(null)}>Go to Blocks</button>
    </div>
  {:else}
    <div class="pick">
      <span class="faint">Block</span>
      <div class="chips">
        {#each blocks as b (b.name)}
          <button class="chip" class:on={b.name === selected} onclick={() => (ui.youtubeBlock = b.name)}>
            {b.name}
            {#if b.youtubeCount}<span class="n">{b.youtubeCount}</span>{/if}
            {#if b.active}<span class="live" title="Active"></span>{/if}
          </button>
        {/each}
      </div>
    </div>

    {#if block && block.name === selected}
      <section class="card">
        <div class="sec-head">
          <div class="title">
            <h2>{block.name}</h2>
            {#if block.locked}
              <span class="badge badge-locked"><span class="dot"></span>Locked</span>
            {:else if block.active}
              <span class="badge badge-active"><span class="dot"></span>Active</span>
            {:else}
              <span class="badge">Inactive</span>
            {/if}
          </div>
          <div class="actions">
            {#if !block.active && block.youtube.length}
              <button class="btn btn-sm btn-primary" onclick={() => (ui.startDialog = block!.name)}>Start…</button>
            {/if}
            <button class="btn btn-sm btn-ghost" onclick={() => openBlock(block!.name)}>Open block</button>
          </div>
        </div>
        <YouTubeRules {block} onchange={load} />
      </section>
    {/if}
  {/if}

  <details class="how">
    <summary class="dim">How it works</summary>
    <ul class="dim">
      <li>
        While a block with YouTube rules is active, the Open Turkey service routes youtube.com through a small
        local filter that hides what you picked. Firefox, Chrome, Chromium and Brave are covered, with no extension.
      </li>
      <li>
        Browsers trust the filter through a temporary certificate that is limited to youtube.com and only exists
        while the filter is on. Nothing is written to your browser profiles.
      </li>
      <li>
        When the block ends, open YouTube tabs return to normal within about a second. When it starts, reload
        YouTube tabs that were already open.
      </li>
      <li>Snap and Flatpak browsers can't use the filter and will show a certificate error on YouTube instead.</li>
    </ul>
  </details>
</div>

<style>
  .page {
    padding: 28px;
    max-width: 900px;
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
  .pick {
    display: flex;
    align-items: baseline;
    gap: 12px;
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
  section {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 16px;
  }
  .sec-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
  }
  .title,
  .actions {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .empty {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
    padding: 20px;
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
