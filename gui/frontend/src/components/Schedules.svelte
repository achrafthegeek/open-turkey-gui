<script lang="ts">
  import { onMount } from "svelte";
  import { api } from "../lib/api";
  import { ui, run, showError, openBlock } from "../lib/state.svelte";
  import type { Schedule } from "../lib/types";
  import { ALL_DAYS, DAY_LABELS, WEEKDAYS, WEEKEND, formatClock, formatDays, parseClock } from "../lib/format";
  import { YOUTUBE_BLOCK, displayName, isBuiltin } from "../lib/youtube";

  // only: show and add schedules for this block alone, embedded in another
  // page (the YouTube page uses it for the YouTube blocker).
  let { only = null }: { only?: string | null } = $props();

  let all = $state<Schedule[]>([]);
  const schedules = $derived(only ? all.filter((s) => s.block === only) : all);
  let loading = $state(true);

  // Initial values only: an embedded list always belongs to the same block.
  // svelte-ignore state_referenced_locally
  let block = $state(only ?? "");
  let days = $state(WEEKDAYS);
  let from = $state("09:00");
  let to = $state("17:00");
  // svelte-ignore state_referenced_locally
  let lock = $state(only === YOUTUBE_BLOCK);
  let lockChars = $state(300);
  let busy = $state(false);

  // Regular blocks by name, then the YouTube blocker (if it has rules).
  const blockNames = $derived([
    ...(ui.status?.blocks ?? []).filter((b) => !isBuiltin(b.name)).map((b) => b.name).sort(),
    ...(ui.status?.blocks ?? []).filter((b) => b.name === YOUTUBE_BLOCK && b.youtubeCount > 0).map((b) => b.name),
  ]);
  $effect(() => {
    if (!block && blockNames.length) block = blockNames[0];
  });

  const startMin = $derived(parseClock(from));
  const endMin = $derived(parseClock(to));
  const overnight = $derived(startMin !== null && endMin !== null && endMin <= startMin);
  const valid = $derived(
    !!block && days > 0 && startMin !== null && endMin !== null && startMin !== endMin && (!lock || lockChars >= 1),
  );

  async function load() {
    try {
      all = await api.schedules();
    } catch (e) {
      showError(e);
    } finally {
      loading = false;
    }
  }
  onMount(load);
  // Reload after a change made elsewhere (e.g. a locked schedule removed
  // through the typing challenge).
  let seenRev = ui.scheduleRev;
  $effect(() => {
    if (ui.scheduleRev !== seenRev) {
      seenRev = ui.scheduleRev;
      load();
    }
  });

  async function add(e: SubmitEvent) {
    e.preventDefault();
    if (!valid) return;
    busy = true;
    const ok = await run(
      () => api.createSchedule({ block, days, startMin: startMin!, endMin: endMin!, locked: lock, lockChars: lock ? lockChars : 0 }),
      "Schedule added",
    );
    busy = false;
    if (ok) ui.scheduleRev++;
  }

  async function remove(s: Schedule) {
    if (s.locked) {
      ui.scheduleUnlock = s; // typing challenge
      return;
    }
    if (await run(() => api.deleteSchedule(s.id), "Schedule removed")) ui.scheduleRev++;
  }

  function toggleDay(i: number) {
    days ^= 1 << i;
  }

  // Same rule as internal/core.CurrentWindow: a window belongs to the day it starts.
  function inWindow(s: Schedule, nowMs: number): boolean {
    const now = new Date(nowMs);
    const crosses = s.endMin <= s.startMin;
    for (const offset of crosses ? [0, -1] : [0]) {
      const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() + offset);
      const bit = 1 << ((d.getDay() + 6) % 7);
      if (!(s.days & bit)) continue;
      const start = new Date(d.getFullYear(), d.getMonth(), d.getDate(), 0, s.startMin);
      const end = new Date(d.getFullYear(), d.getMonth(), d.getDate() + (crosses ? 1 : 0), 0, s.endMin);
      if (now >= start && now < end) return true;
    }
    return false;
  }
</script>

<div class="page" class:embedded={!!only}>
  {#if !only}
    <header>
      <h1>Schedules</h1>
      <p class="dim">Start blocks automatically at set times. Each window runs once — if you unlock early, it won't restart until the next one.</p>
    </header>
  {/if}

  <form class="card new" onsubmit={add}>
    <h3>New schedule</h3>
    {#if !only && blockNames.length === 0}
      <p class="faint">Create a block first.</p>
    {:else}
      <div class="row">
        {#if !only}
          <label class="field">
            Block
            <select class="input" bind:value={block}>
              {#each blockNames as n}<option value={n}>{displayName(n)}</option>{/each}
            </select>
          </label>
        {/if}
        <label class="field">
          From
          <input class="input" type="time" bind:value={from} required />
        </label>
        <label class="field">
          To
          <input class="input" type="time" bind:value={to} required />
        </label>
      </div>
      {#if overnight}<p class="note faint">Ends the next day at {to}.</p>{/if}

      <div class="field">
        <span>Days</span>
        <div class="days">
          <div class="chips">
            {#each DAY_LABELS as d, i}
              <button type="button" class="chip day" class:on={days & (1 << i)} onclick={() => toggleDay(i)}>{d}</button>
            {/each}
          </div>
          <div class="chips presets">
            <button type="button" class="btn btn-ghost btn-sm" onclick={() => (days = WEEKDAYS)}>Weekdays</button>
            <button type="button" class="btn btn-ghost btn-sm" onclick={() => (days = WEEKEND)}>Weekends</button>
            <button type="button" class="btn btn-ghost btn-sm" onclick={() => (days = ALL_DAYS)}>Every day</button>
          </div>
        </div>
      </div>

      <div class="row bottom">
        <label class="toggle">
          <input type="checkbox" class="switch" bind:checked={lock} />
          <span>Locked</span>
        </label>
        {#if lock}
          <input class="input num" type="number" min="1" max="100000" bind:value={lockChars} />
          <span class="dim">characters to unlock early</span>
        {/if}
        <button class="btn btn-primary add" disabled={!valid || busy}>Add schedule</button>
      </div>
      {#if lock}
        <p class="faint lock-note">
          A locked schedule starts its sessions locked, and removing the schedule itself takes the same typing
          challenge. Until it's removed, nothing can be taken out of its block and the block can't be deleted.
        </p>
      {/if}
    {/if}
  </form>

  {#if loading}
    <p class="faint">Loading…</p>
  {:else if schedules.length === 0}
    <p class="faint empty">{only ? "No schedules." : "No schedules yet."}</p>
  {:else}
    <div class="list">
      {#each schedules as s (s.id)}
        {@const live = inWindow(s, ui.now)}
        <div class="item card" class:live>
          <div class="when">
            <span class="time mono">{formatClock(s.startMin)} – {formatClock(s.endMin)}</span>
            <span class="dim">{formatDays(s.days)}{s.endMin <= s.startMin ? " · overnight" : ""}</span>
          </div>
          {#if only}
            <span></span>
          {:else}
            <button class="btn btn-ghost btn-sm blk" onclick={() => openBlock(s.block)}>{displayName(s.block)}</button>
          {/if}
          <div class="tags">
            {#if live}<span class="badge badge-active"><span class="dot"></span>In window now</span>{/if}
            {#if s.locked}<span class="badge badge-locked">Locked · {s.lockChars}</span>{/if}
          </div>
          {#if s.locked}
            <button class="btn btn-ghost btn-sm" title="Removing a locked schedule takes the typing challenge" onclick={() => remove(s)}>Remove…</button>
          {:else}
            <button class="btn btn-ghost icon-btn" title="Delete schedule" onclick={() => remove(s)}>✕</button>
          {/if}
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .lock-note {
    margin-top: 10px;
    font-size: 12.5px;
  }
  .page {
    padding: 28px;
    max-width: 1000px;
  }
  .page.embedded {
    padding: 0;
  }
  .embedded .new {
    margin-bottom: 12px;
  }
  header {
    margin-bottom: 22px;
  }
  header p {
    margin-top: 4px;
    max-width: 640px;
  }
  .new {
    display: flex;
    flex-direction: column;
    gap: 16px;
    padding: 18px;
    margin-bottom: 22px;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 12px;
  }
  .row .field:first-child {
    flex: 1;
    min-width: 180px;
  }
  select.input {
    padding-right: 6px;
  }
  .note {
    margin-top: -8px;
    font-size: 12.5px;
  }
  .days {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
  }
  .day {
    width: 52px;
    padding: 0;
  }
  .presets {
    gap: 2px;
  }
  .bottom {
    align-items: center;
  }
  .toggle {
    display: flex;
    gap: 10px;
    align-items: center;
    cursor: pointer;
    font-weight: 550;
  }
  .num {
    width: 96px;
  }
  .add {
    margin-left: auto;
  }
  .list {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .item {
    display: grid;
    grid-template-columns: minmax(200px, 1fr) auto 1fr auto;
    align-items: center;
    gap: 12px;
    padding: 12px 14px;
  }
  .item.live {
    border-color: color-mix(in srgb, var(--accent) 55%, var(--border));
  }
  .when {
    display: flex;
    flex-direction: column;
  }
  .time {
    font-size: 16px;
    font-weight: 600;
  }
  .blk {
    font-weight: 600;
    color: var(--text);
  }
  .tags {
    display: flex;
    gap: 6px;
    justify-content: flex-end;
  }
  .empty {
    padding: 8px 2px;
  }
</style>
