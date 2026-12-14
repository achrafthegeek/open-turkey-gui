<script lang="ts">
  import type { BlockSummary } from "../lib/types";
  import { ui, run, openBlock } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import { formatRemaining, formatTime } from "../lib/format";

  let { block }: { block: BlockSummary } = $props();

  const empty = $derived(block.siteCount + block.appCount + block.youtubeCount === 0);
  const left = $derived(block.expiresAt ? new Date(block.expiresAt).getTime() - ui.now : null);
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="block card" class:active={block.active} class:locked={block.locked} onclick={() => openBlock(block.name)}>
  <div class="top">
    <h2 title={block.name}>{block.name}</h2>
    {#if block.locked}
      <span class="badge badge-locked"><span class="dot"></span>Locked</span>
    {:else if block.active}
      <span class="badge badge-active"><span class="dot"></span>Active</span>
    {:else}
      <span class="badge">Inactive</span>
    {/if}
  </div>

  <div class="counts dim">
    <span><strong>{block.siteCount}</strong> {block.siteCount === 1 ? "website" : "websites"}</span>
    <span><strong>{block.appCount}</strong> {block.appCount === 1 ? "app" : "apps"}</span>
    {#if block.youtubeCount}<span><strong>▶ {block.youtubeCount}</strong> YouTube</span>{/if}
  </div>

  <div class="timer">
    {#if block.active && left !== null}
      <span class="mono big">{formatRemaining(left)}</span>
      <span class="faint">left · ends {formatTime(block.expiresAt!)}</span>
    {:else if block.active}
      <span class="faint">Until stopped</span>
    {:else if empty}
      <span class="faint">Add websites, apps or YouTube rules to start</span>
    {:else}
      <span class="faint">Ready</span>
    {/if}
  </div>

  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="actions" onclick={(e) => e.stopPropagation()}>
    {#if !block.active}
      <button class="btn btn-primary btn-sm" disabled={empty} onclick={() => (ui.startDialog = block.name)}>Start</button>
    {:else if block.locked}
      <button class="btn btn-danger btn-sm" onclick={() => (ui.unlockDialog = block.name)}>Unlock…</button>
    {:else}
      <button class="btn btn-sm" onclick={() => run(() => api.stop(block.name), `Stopped “${block.name}”`)}>Stop</button>
    {/if}
    <button class="btn btn-ghost btn-sm" onclick={() => openBlock(block.name)}>Edit</button>
  </div>
</div>

<style>
  .block {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 16px;
    cursor: pointer;
    transition: border-color 0.12s, transform 0.12s;
  }
  .block:hover {
    border-color: var(--text-faint);
  }
  .block.active {
    border-color: color-mix(in srgb, var(--accent) 55%, var(--border));
  }
  .block.locked {
    border-color: color-mix(in srgb, var(--danger) 55%, var(--border));
  }
  .top {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 10px;
  }
  h2 {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .counts {
    display: flex;
    gap: 14px;
    font-size: 13px;
  }
  .counts strong {
    color: var(--text);
  }
  .timer {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-height: 26px;
    font-size: 13px;
  }
  .big {
    font-size: 20px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .actions {
    display: flex;
    gap: 6px;
    margin-top: auto;
  }
</style>
