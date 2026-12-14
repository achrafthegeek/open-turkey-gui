<script lang="ts">
  import { ui, run, openBlock } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import BlockCard from "./BlockCard.svelte";
  import { isBuiltin } from "../lib/youtube";

  let newName = $state("");
  let creating = $state(false);

  // Active first, then by name.
  const blocks = $derived(
    [...(ui.status?.blocks ?? [])].filter((b) => !isBuiltin(b.name)).sort(
      (a, b) => Number(b.active) - Number(a.active) || a.name.localeCompare(b.name),
    ),
  );

  async function create(e: SubmitEvent) {
    e.preventDefault();
    const name = newName.trim();
    if (!name) return;
    creating = true;
    const ok = await run(() => api.createBlock(name));
    creating = false;
    if (ok) {
      newName = "";
      openBlock(name);
    }
  }
</script>

<div class="page">
  <header>
    <div>
      <h1>Blocks</h1>
      <p class="dim">Group websites and apps, then start a block to keep them out of reach.</p>
    </div>
    <form onsubmit={create}>
      <input class="input" placeholder="New block name, e.g. Social media" bind:value={newName} maxlength="60" />
      <button class="btn btn-primary" disabled={!newName.trim() || creating}>Create</button>
    </form>
  </header>

  {#if blocks.length === 0}
    <div class="empty card">
      <div class="art" aria-hidden="true">▦</div>
      <h2>No blocks yet</h2>
      <p class="dim">Create your first block above — for example “Social media” with reddit.com and discord.</p>
    </div>
  {:else}
    <div class="grid">
      {#each blocks as b (b.name)}
        <BlockCard block={b} />
      {/each}
    </div>
  {/if}
</div>

<style>
  .page {
    padding: 28px;
    max-width: 1100px;
  }
  header {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: flex-end;
    gap: 16px;
    margin-bottom: 24px;
  }
  header p {
    margin-top: 4px;
  }
  form {
    display: flex;
    gap: 8px;
  }
  form .input {
    width: 260px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(250px, 1fr));
    gap: 14px;
  }
  .empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    padding: 56px 24px;
    text-align: center;
  }
  .art {
    font-size: 34px;
    color: var(--accent);
  }
</style>
