<script lang="ts">
  import Modal from "./Modal.svelte";
  import { api } from "../lib/api";
  import { run, toast } from "../lib/state.svelte";
  import { formatDuration } from "../lib/format";
  import { YOUTUBE_BLOCK, displayName } from "../lib/youtube";

  let { name, onclose }: { name: string; onclose: () => void } = $props();

  const presets = [
    { label: "Until stopped", sec: 0 },
    { label: "25 min", sec: 25 * 60 },
    { label: "1 hour", sec: 3600 },
    { label: "2 hours", sec: 7200 },
    { label: "4 hours", sec: 4 * 3600 },
  ];
  const lockPresets = [100, 300, 600, 1000];

  let durationSec = $state(0);
  let custom = $state(false);
  let customH = $state(1);
  let customM = $state(30);
  // The YouTube blocker is usually started locked: that's what it's for.
  // svelte-ignore state_referenced_locally
  let lock = $state(name === YOUTUBE_BLOCK);
  let lockChars = $state(300);
  let busy = $state(false);

  const effectiveSec = $derived(custom ? Math.max(0, customH * 3600 + customM * 60) : durationSec);
  const endsAt = $derived(
    effectiveSec > 0
      ? new Date(Date.now() + effectiveSec * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
      : "",
  );
  const valid = $derived(effectiveSec >= 0 && (!custom || effectiveSec > 0) && (!lock || (lockChars >= 1 && lockChars <= 100000)));

  async function start() {
    busy = true;
    const ok = await run(() => api.start(name, { lock, lockChars: lock ? lockChars : 0, durationSec: effectiveSec }));
    busy = false;
    if (ok) {
      toast(`“${displayName(name)}” is now blocking${effectiveSec ? ` until ${endsAt}` : ""}`);
      onclose();
    }
  }
</script>

<Modal
  title={`Start “${displayName(name)}”`}
  subtitle={name === YOUTUBE_BLOCK
    ? "YouTube is filtered immediately in every browser. Locked with no time limit, only the typing challenge switches it off."
    : "Blocking applies immediately to every browser and app."}
  {onclose}
>
  <div class="group">
    <h3>Duration</h3>
    <div class="chips">
      {#each presets as p}
        <button class="chip" class:on={!custom && durationSec === p.sec} onclick={() => { custom = false; durationSec = p.sec; }}>{p.label}</button>
      {/each}
      <button class="chip" class:on={custom} onclick={() => (custom = true)}>Custom…</button>
    </div>
    {#if custom}
      <div class="custom">
        <input class="input num" type="number" min="0" max="168" bind:value={customH} /> <span class="dim">h</span>
        <input class="input num" type="number" min="0" max="59" bind:value={customM} /> <span class="dim">min</span>
      </div>
    {/if}
  </div>

  <div class="group">
    <label class="toggle">
      <input type="checkbox" class="switch" bind:checked={lock} />
      <span>
        <strong>Lock this block</strong>
        <span class="dim">Stopping early requires typing a long random text.</span>
      </span>
    </label>
    {#if lock}
      <div class="lockopts">
        <span class="dim">Challenge length</span>
        <div class="chips">
          {#each lockPresets as n}
            <button class="chip" class:on={lockChars === n} onclick={() => (lockChars = n)}>{n}</button>
          {/each}
        </div>
        <input class="input num" type="number" min="1" max="100000" bind:value={lockChars} />
        <span class="dim">characters</span>
      </div>
    {/if}
  </div>

  <div class="summary" class:locked={lock}>
    {#if effectiveSec > 0}
      Blocks for <strong>{formatDuration(effectiveSec)}</strong> — ends automatically at <strong>{endsAt}</strong>.
    {:else}
      Blocks <strong>until you stop it</strong>.
    {/if}
    {#if lock}
      Ending it sooner means typing <strong>{lockChars}</strong> random characters exactly.
    {/if}
  </div>

  {#snippet footer()}
    <button class="btn btn-ghost" onclick={onclose}>Cancel</button>
    <button class="btn btn-primary" disabled={!valid || busy} onclick={start}>{lock ? "Start locked" : "Start blocking"}</button>
  {/snippet}
</Modal>

<style>
  .group {
    display: flex;
    flex-direction: column;
    gap: 10px;
    margin-bottom: 20px;
  }
  .custom,
  .lockopts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
  }
  .lockopts {
    padding-left: 48px;
  }
  .num {
    width: 86px;
  }
  .toggle {
    display: flex;
    gap: 12px;
    align-items: flex-start;
    cursor: pointer;
  }
  .toggle > span {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .summary {
    padding: 12px 14px;
    border-radius: var(--radius-sm);
    background: var(--accent-soft);
    font-size: 13px;
  }
  .summary.locked {
    background: var(--danger-soft);
  }
</style>
