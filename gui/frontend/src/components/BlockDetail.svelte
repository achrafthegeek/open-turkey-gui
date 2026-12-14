<script lang="ts">
  import { ui, run, openBlock, showError } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import type { Block } from "../lib/types";
  import { formatRemaining, formatTime, splitItems } from "../lib/format";
  import AppPicker from "./AppPicker.svelte";
  import YouTubeRules from "./YouTubeRules.svelte";

  let { name }: { name: string } = $props();

  let block = $state<Block | null>(null);
  let siteInput = $state("");
  let appInput = $state("");
  let picker = $state(false);
  let confirmDelete = $state(false);
  let busy = $state(false);

  // Summary from the status (refreshed every 2 s). When it changes we reload
  // the details, so the view reflects actions taken from the CLI or the tray.
  const summary = $derived(ui.status?.blocks.find((b) => b.name === name));
  const sig = $derived(
    summary
      ? `${summary.siteCount}|${summary.appCount}|${summary.youtubeCount}|${summary.active}|${summary.locked}|${summary.expiresAt}|${ui.scheduleRev}`
      : "",
  );

  async function load() {
    try {
      block = await api.getBlock(name);
    } catch (e) {
      showError(e);
      openBlock(null);
    }
  }

  $effect(() => {
    sig; // dependency
    load();
  });

  const left = $derived(block?.expiresAt ? new Date(block.expiresAt).getTime() - ui.now : null);
  // Active and locked: items can be added but not removed (the daemon refuses
  // it too), so the lock can't be bypassed by emptying the block.
  // A locked schedule freezes removals the same way, so the block can't be
  // emptied before the window starts.
  const lockedActive = $derived(!!block && ((block.active && block.locked) || !!block.scheduleLocked));
  const empty = $derived(!!block && block.sites.length + block.apps.length + block.youtube.length === 0);

  // App blocking also matches the name as a substring of the command line,
  // so short names can match too many processes.
  const shortApps = $derived(splitItems(appInput).filter((a) => a.length > 0 && a.length < 4));

  async function addSites(e: SubmitEvent) {
    e.preventDefault();
    const items = splitItems(siteInput);
    if (!items.length) return;
    busy = true;
    if (await run(() => api.addSites(name, items))) siteInput = "";
    busy = false;
    load();
  }

  async function addApps(items: string[]) {
    if (!items.length) return false;
    busy = true;
    const ok = await run(() => api.addApps(name, items));
    busy = false;
    load();
    return ok;
  }

  async function submitApps(e: SubmitEvent) {
    e.preventDefault();
    if (await addApps(splitItems(appInput))) appInput = "";
  }

  async function removeSite(s: string) {
    await run(() => api.removeSites(name, [s]));
    load();
  }

  async function removeApp(a: string) {
    await run(() => api.removeApps(name, [a]));
    load();
  }

  async function del() {
    if (await run(() => api.removeBlock(name), `Deleted “${name}”`)) openBlock(null);
  }
</script>

<div class="page">
  <button class="back btn btn-ghost btn-sm" onclick={() => openBlock(null)}>← All blocks</button>

  {#if block}
    <header>
      <div class="title">
        <h1>{block.name}</h1>
        {#if block.locked}
          <span class="badge badge-locked"><span class="dot"></span>Locked · {block.lockChars} chars</span>
        {:else if block.active}
          <span class="badge badge-active"><span class="dot"></span>Active</span>
        {:else}
          <span class="badge">Inactive</span>
        {/if}
      </div>
      <div class="actions">
        {#if !block.active}
          <button class="btn btn-primary" disabled={empty} onclick={() => (ui.startDialog = name)}>Start…</button>
          {#if block.scheduleLocked}
            <button class="btn btn-ghost" disabled title="This block has a locked schedule: remove that schedule first">Delete block</button>
          {:else if confirmDelete}
            <span class="dim">Delete this block?</span>
            <button class="btn btn-danger" onclick={del}>Delete</button>
            <button class="btn btn-ghost" onclick={() => (confirmDelete = false)}>Cancel</button>
          {:else}
            <button class="btn btn-ghost" onclick={() => (confirmDelete = true)}>Delete block</button>
          {/if}
        {:else if block.locked}
          <button class="btn btn-danger" onclick={() => (ui.unlockDialog = name)}>Unlock…</button>
        {:else}
          <button class="btn" onclick={() => run(() => api.stop(name), `Stopped “${name}”`)}>Stop</button>
        {/if}
      </div>
    </header>

    {#if block.active}
      <div class="status card" class:locked={block.locked}>
        {#if left !== null}
          <span class="mono big">{formatRemaining(left)}</span>
          <span class="dim">remaining — ends at {formatTime(block.expiresAt!)}</span>
        {:else}
          <span class="dim">Active until you stop it{block.locked ? " (requires the typing challenge)" : ""}.</span>
        {/if}
      </div>
    {:else if empty}
      <p class="hint dim">Add at least one website, app or YouTube rule, then start the block.</p>
    {/if}
    {#if block.active && block.locked}
      <p class="hint dim">Locked: you can add to this block, but nothing can be removed until it ends or is unlocked.</p>
    {:else if block.scheduleLocked}
      <p class="hint dim">
        This block has a locked schedule: you can add to it, but nothing can be removed (and it can't be deleted)
        until that schedule is removed, which takes the typing challenge.
        <button class="btn btn-ghost btn-sm" onclick={() => (ui.view = "schedules")}>Schedules</button>
      </p>
    {/if}

    <div class="cols">
      <section class="card">
        <div class="sec-head">
          <h3>Websites</h3>
          <span class="faint">{block.sites.length}</span>
        </div>
        <p class="help faint">Subdomains are blocked too. Paste full URLs or several domains at once.</p>
        <form onsubmit={addSites}>
          <input class="input" placeholder="youtube.com, reddit.com" bind:value={siteInput} />
          <button class="btn" disabled={busy || !siteInput.trim()}>Add</button>
        </form>
        <ul>
          {#each block.sites as s (s)}
            <li>
              <span class="item mono">{s}</span>
              {#if !lockedActive}
                <button class="btn btn-ghost icon-btn" title="Remove" onclick={() => removeSite(s)}>✕</button>
              {/if}
            </li>
          {:else}
            <li class="none faint">No websites</li>
          {/each}
        </ul>
      </section>

      <section class="card">
        <div class="sec-head">
          <h3>Apps</h3>
          <span class="faint">{block.apps.length}</span>
        </div>
        <p class="help faint">Matched by process name. Running instances are closed immediately.</p>
        <form onsubmit={submitApps}>
          <input class="input" placeholder="Process name, e.g. discord" bind:value={appInput} />
          <button class="btn" disabled={busy || !appInput.trim()}>Add</button>
          <button type="button" class="btn btn-primary" onclick={() => (picker = true)}>Browse…</button>
        </form>
        {#if shortApps.length}
          <p class="warn">“{shortApps[0]}” is very short and may match unrelated processes.</p>
        {/if}
        <ul>
          {#each block.apps as a (a)}
            <li>
              <span class="item mono">{a}</span>
              {#if !lockedActive}
                <button class="btn btn-ghost icon-btn" title="Remove" onclick={() => removeApp(a)}>✕</button>
              {/if}
            </li>
          {:else}
            <li class="none faint">No apps</li>
          {/each}
        </ul>
      </section>

      <section class="card yt">
        <div class="sec-head">
          <h3>YouTube</h3>
          <span class="faint">{block.youtube.length} / 7</span>
        </div>
        <p class="help faint">Hide the parts of YouTube that pull you in, in every browser. Applies while the block is active.</p>
        <YouTubeRules {block} onchange={load} />
      </section>
    </div>
  {:else}
    <p class="faint">Loading…</p>
  {/if}
</div>

{#if picker && block}
  <AppPicker existing={block.apps} onclose={() => (picker = false)} onadd={addApps} />
{/if}

<style>
  .page {
    padding: 20px 28px 28px;
    max-width: 1100px;
  }
  .back {
    margin: 0 0 12px -10px;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: center;
    gap: 14px;
    margin-bottom: 16px;
  }
  .title {
    display: flex;
    align-items: center;
    gap: 12px;
    min-width: 0;
  }
  h1 {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .status {
    display: flex;
    align-items: baseline;
    gap: 12px;
    padding: 14px 16px;
    margin-bottom: 16px;
    border-color: color-mix(in srgb, var(--accent) 55%, var(--border));
    background: var(--accent-soft);
  }
  .status.locked {
    border-color: color-mix(in srgb, var(--danger) 55%, var(--border));
    background: var(--danger-soft);
  }
  .big {
    font-size: 24px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .hint {
    margin-bottom: 16px;
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
    gap: 14px;
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 16px;
    min-height: 240px;
  }
  section.yt {
    grid-column: 1 / -1;
    min-height: 0;
  }
  .sec-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }
  .help {
    font-size: 12.5px;
    margin-top: -4px;
  }
  form {
    display: flex;
    gap: 6px;
  }
  form .input {
    flex: 1;
  }
  .warn {
    font-size: 12.5px;
    color: #f59f00;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
    overflow: auto;
    max-height: 360px;
  }
  li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 5px 6px 5px 10px;
    border-radius: 6px;
  }
  li:hover {
    background: var(--bg-elev-2);
  }
  .item {
    font-size: 13px;
    overflow: hidden;
    text-overflow: ellipsis;
    user-select: text;
  }
  .none {
    padding: 10px;
  }
  .none:hover {
    background: none;
  }
</style>
