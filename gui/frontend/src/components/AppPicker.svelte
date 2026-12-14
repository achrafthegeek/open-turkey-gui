<script lang="ts">
  import { onMount } from "svelte";
  import Modal from "./Modal.svelte";
  import { api } from "../lib/api";
  import { showError } from "../lib/state.svelte";
  import type { App } from "../lib/types";

  let {
    existing,
    onclose,
    onadd,
  }: {
    existing: string[];
    onclose: () => void;
    onadd: (procs: string[]) => Promise<boolean>;
  } = $props();

  let tab = $state<"installed" | "running">("installed");
  let installed = $state<App[]>([]);
  let running = $state<App[]>([]);
  let loading = $state(true);
  let query = $state("");
  let selected = $state<Record<string, boolean>>({});
  let adding = $state(false);

  const have = $derived(new Set(existing.map((e) => e.toLowerCase())));

  onMount(async () => {
    try {
      [installed, running] = await Promise.all([api.installedApps(), api.runningApps()]);
    } catch (e) {
      showError(e);
    } finally {
      loading = false;
    }
  });

  const list = $derived.by(() => {
    const src = tab === "installed" ? installed : running;
    const q = query.trim().toLowerCase();
    if (!q) return src;
    return src.filter(
      (a) => a.label.toLowerCase().includes(q) || a.process.toLowerCase().includes(q),
    );
  });

  const chosen = $derived(Object.keys(selected).filter((k) => selected[k]));

  function toggle(a: App) {
    if (have.has(a.process.toLowerCase())) return;
    selected[a.process] = !selected[a.process];
  }

  async function add() {
    adding = true;
    const ok = await onadd(chosen);
    adding = false;
    if (ok) onclose();
  }
</script>

<Modal title="Choose apps to block" subtitle="Pick installed apps or something that's running right now." width={560} {onclose}>
  <div class="bar">
    <div class="tabs">
      <button class="chip" class:on={tab === "installed"} onclick={() => (tab = "installed")}>
        Installed <span class="n">{installed.length}</span>
      </button>
      <button class="chip" class:on={tab === "running"} onclick={() => (tab = "running")}>
        Running <span class="n">{running.length}</span>
      </button>
    </div>
    <!-- svelte-ignore a11y_autofocus -->
    <input class="input" placeholder="Search…" bind:value={query} autofocus />
  </div>

  <div class="list">
    {#if loading}
      <p class="faint pad">Looking for apps…</p>
    {:else}
      {#each list as a (a.source + a.process)}
        {@const already = have.has(a.process.toLowerCase())}
        <label class="row" class:disabled={already}>
          <input type="checkbox" checked={already || !!selected[a.process]} disabled={already} onchange={() => toggle(a)} />
          <span class="text">
            <span class="label">{a.label}</span>
            <span class="proc mono faint">{a.process}{already ? " · already in block" : ""}</span>
          </span>
          {#if a.process.length < 4}<span class="short" title="Very short names may match unrelated processes">short</span>{/if}
        </label>
      {:else}
        <p class="faint pad">No apps match “{query}”.</p>
      {/each}
    {/if}
  </div>

  {#snippet footer()}
    <span class="faint sel">{chosen.length ? `${chosen.length} selected` : ""}</span>
    <button class="btn btn-ghost" onclick={onclose}>Cancel</button>
    <button class="btn btn-primary" disabled={!chosen.length || adding} onclick={add}>
      Add {chosen.length || ""} {chosen.length === 1 ? "app" : "apps"}
    </button>
  {/snippet}
</Modal>

<style>
  .bar {
    display: flex;
    gap: 10px;
    align-items: center;
    margin-bottom: 12px;
  }
  .tabs {
    display: flex;
    gap: 6px;
  }
  .n {
    opacity: 0.7;
    margin-left: 3px;
  }
  .bar .input {
    flex: 1;
  }
  .list {
    height: 380px;
    overflow: auto;
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    background: var(--bg);
  }
  .row {
    display: flex;
    align-items: center;
    gap: 11px;
    padding: 8px 12px;
    border-bottom: 1px solid var(--border);
    cursor: pointer;
  }
  .row:last-child {
    border-bottom: 0;
  }
  .row:hover {
    background: var(--bg-elev-2);
  }
  .row.disabled {
    opacity: 0.55;
    cursor: default;
  }
  .row input {
    accent-color: var(--accent);
    width: 16px;
    height: 16px;
  }
  .text {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .label {
    font-weight: 550;
  }
  .proc {
    font-size: 12px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .short {
    margin-left: auto;
    font-size: 11px;
    color: #f59f00;
  }
  .pad {
    padding: 16px;
  }
  .sel {
    margin-right: auto;
    align-self: center;
  }
</style>
