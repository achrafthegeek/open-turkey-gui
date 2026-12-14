<script lang="ts">
  // On/off switches for a block's YouTube rules. Used by the block page and
  // by the YouTube page. While the block is active and locked, rules can be
  // added but not removed (the daemon refuses it too).
  import { run } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import type { Block } from "../lib/types";
  import { youtubeRules, allYouTubeRules } from "../lib/youtube";

  let { block, onchange }: { block: Block; onchange: () => void } = $props();

  let busy = $state(false);
  // Removing is refused while the block is active and locked, or while it has
  // a locked schedule.
  const lockedActive = $derived((block.active && block.locked) || !!block.scheduleLocked);
  const lockReason = $derived(
    block.active && block.locked ? "Locked until the block ends or is unlocked" : "Locked by a locked schedule",
  );
  const missing = $derived(allYouTubeRules.filter((k) => !block.youtube.includes(k)));
  const fullyBlocked = $derived(
    block.sites.some((s) => s.replace(/^www\./, "") === "youtube.com"),
  );

  async function set(key: string, on: boolean) {
    busy = true;
    await run(() => (on ? api.addYouTube(block.name, [key]) : api.removeYouTube(block.name, [key])));
    busy = false;
    onchange();
  }

  async function all(on: boolean) {
    busy = true;
    await run(() =>
      on ? api.addYouTube(block.name, missing) : api.removeYouTube(block.name, [...block.youtube]),
    );
    busy = false;
    onchange();
  }
</script>

<div class="rules">
  {#if fullyBlocked}
    <p class="note">This block also lists youtube.com as a website, so YouTube is blocked outright while it's active.</p>
  {/if}

  <ul>
    {#each youtubeRules as r (r.key)}
      {@const on = block.youtube.includes(r.key)}
      <li>
        <label class:on>
          <span class="txt">
            <span class="label">{r.label}</span>
            <span class="help faint">{r.help}</span>
          </span>
          <input
            type="checkbox"
            class="switch"
            checked={on}
            disabled={busy || (on && lockedActive)}
            title={on && lockedActive ? lockReason : ""}
            onchange={(e) => set(r.key, e.currentTarget.checked)}
          />
        </label>
      </li>
    {/each}
  </ul>

  <div class="foot">
    {#if missing.length}
      <button class="btn btn-sm btn-primary" disabled={busy} onclick={() => all(true)}>Hide everything</button>
    {/if}
    {#if block.youtube.length && !lockedActive}
      <button class="btn btn-sm btn-ghost" disabled={busy} onclick={() => all(false)}>Clear</button>
    {/if}
    {#if lockedActive && block.youtube.length}
      <span class="faint small">Locked: rules can be added, not removed.</span>
    {/if}
  </div>
</div>

<style>
  .rules {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  label {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 14px;
    padding: 8px 8px 8px 10px;
    border-radius: 7px;
    cursor: pointer;
  }
  label:hover {
    background: var(--bg-elev-2);
  }
  .txt {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .label {
    font-weight: 550;
  }
  label.on .label {
    color: var(--accent);
  }
  .help {
    font-size: 12.5px;
  }
  .switch {
    flex: none;
  }
  .foot {
    display: flex;
    align-items: center;
    gap: 8px;
    min-height: 28px;
  }
  .small {
    font-size: 12.5px;
  }
  .note {
    font-size: 12.5px;
    padding: 8px 10px;
    border-radius: 7px;
    background: var(--accent-soft);
  }
</style>
