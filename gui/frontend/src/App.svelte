<script lang="ts">
  import { onMount } from "svelte";
  import { ui, toasts, dismiss, init, refresh } from "./lib/state.svelte";
  import { api } from "./lib/api";
  import Dashboard from "./components/Dashboard.svelte";
  import Blocks from "./components/Blocks.svelte";
  import BlockDetail from "./components/BlockDetail.svelte";
  import Schedules from "./components/Schedules.svelte";
  import YouTube from "./components/YouTube.svelte";
  import Redirect from "./components/Redirect.svelte";
  import { isBuiltin } from "./lib/youtube";
  import StartDialog from "./components/StartDialog.svelte";
  import UnlockDialog from "./components/UnlockDialog.svelte";

  onMount(init);

  const activeCount = $derived(ui.status?.blocks.filter((b) => b.active).length ?? 0);
  const lockedCount = $derived(ui.status?.blocks.filter((b) => b.locked).length ?? 0);
</script>

<div class="shell">
  <aside>
    <div class="brand">
      <div class="logo" aria-hidden="true"></div>
      <div>
        <div class="name">Open Turkey</div>
        <div class="tag faint">Stay focused</div>
      </div>
    </div>

    <nav>
      <button class:on={ui.view === "dashboard"} onclick={() => (ui.view = "dashboard")}>
        <span class="ico">◉</span> Dashboard
        {#if activeCount}
          <span class="count {lockedCount ? 'locked' : 'live'}" title="{activeCount} running{lockedCount ? `, ${lockedCount} locked` : ''}">
            {activeCount}
          </span>
        {/if}
      </button>
      <button class:on={ui.view === "blocks"} onclick={() => { ui.view = "blocks"; ui.block = null; }}>
        <span class="ico">▦</span> Blocks
        {#if ui.status}<span class="count">{ui.status.blocks.filter((b) => !isBuiltin(b.name)).length}</span>{/if}
      </button>
      <button class:on={ui.view === "youtube"} onclick={() => (ui.view = "youtube")}>
        <span class="ico">▶</span> YouTube
        {#if ui.status?.filter?.active}<span class="count live" title="Filtering YouTube now">on</span>{/if}
      </button>
      <button class:on={ui.view === "redirect"} onclick={() => (ui.view = "redirect")}>
        <span class="ico">↪</span> Redirect
        {#if ui.status?.redirect?.active}<span class="count live" title="Redirecting blocked websites now">on</span>{/if}
      </button>
      <button class:on={ui.view === "schedules"} onclick={() => (ui.view = "schedules")}>
        <span class="ico">◷</span> Schedules
      </button>
    </nav>

    <div class="summary card">
      {#if !ui.connected}
        <span class="badge badge-locked"><span class="dot"></span>Service offline</span>
      {:else if activeCount === 0}
        <span class="badge"><span class="dot"></span>Nothing blocked</span>
      {:else}
        <span class="badge {lockedCount ? 'badge-locked' : 'badge-active'}">
          <span class="dot"></span>{activeCount} active{lockedCount ? ` · ${lockedCount} locked` : ""}
        </span>
      {/if}
      <p class="faint">Blocking keeps running when this window is closed.</p>
    </div>

    <button class="btn btn-ghost btn-sm quit" onclick={() => api.quit()}>Quit app</button>
  </aside>

  <main>
    {#if ui.loaded && !ui.connected}
      <div class="offline">
        <strong>The Open Turkey service isn't reachable.</strong>
        <span>Start it with <code>sudo systemctl start open-turkey</code>, then retry.</span>
        <button class="btn btn-sm" onclick={refresh}>Retry</button>
      </div>
    {/if}

    {#if !ui.loaded}
      <div class="loading faint">Connecting to the service…</div>
    {:else if ui.view === "dashboard"}
      <Dashboard />
    {:else if ui.view === "schedules"}
      <Schedules />
    {:else if ui.view === "youtube"}
      <YouTube />
    {:else if ui.view === "redirect"}
      <Redirect />
    {:else if ui.block}
      {#key ui.block}<BlockDetail name={ui.block} />{/key}
    {:else}
      <Blocks />
    {/if}
  </main>
</div>

{#if ui.startDialog}
  <StartDialog name={ui.startDialog} onclose={() => (ui.startDialog = null)} />
{/if}
{#if ui.unlockDialog}
  <UnlockDialog name={ui.unlockDialog} onclose={() => (ui.unlockDialog = null)} />
{/if}
{#if ui.scheduleUnlock}
  <UnlockDialog schedule={ui.scheduleUnlock} onclose={() => (ui.scheduleUnlock = null)} />
{/if}

<div class="toasts">
  {#each toasts as t (t.id)}
    <button class="toast {t.kind}" onclick={() => dismiss(t.id)}>{t.text}</button>
  {/each}
</div>

<style>
  .shell {
    display: grid;
    grid-template-columns: 228px 1fr;
    height: 100%;
  }
  aside {
    display: flex;
    flex-direction: column;
    gap: 22px;
    padding: 20px 14px;
    border-right: 1px solid var(--border);
    background: var(--bg-elev);
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 0 6px;
  }
  .logo {
    width: 34px;
    height: 34px;
    border-radius: 9px;
    background:
      radial-gradient(circle, transparent 46%, #fff 47%, #fff 60%, transparent 61%),
      linear-gradient(45deg, transparent 46%, #fff 46%, #fff 54%, transparent 54%) center / 60% 60% no-repeat,
      var(--accent);
  }
  .name {
    font-weight: 700;
    font-size: 15px;
  }
  .tag {
    font-size: 12px;
  }
  nav {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  nav button {
    display: flex;
    align-items: center;
    gap: 10px;
    height: 36px;
    padding: 0 10px;
    border: 0;
    border-radius: var(--radius-sm);
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    font-weight: 550;
    cursor: pointer;
    text-align: left;
  }
  nav button:hover {
    background: var(--bg-elev-2);
    color: var(--text);
  }
  nav button.on {
    background: var(--accent-soft);
    color: var(--accent);
  }
  .ico {
    width: 18px;
    text-align: center;
  }
  .count {
    margin-left: auto;
    font-size: 12px;
    color: var(--text-faint);
  }
  .count.live {
    color: var(--ok);
    font-weight: 600;
  }
  .count.locked {
    color: var(--danger);
    font-weight: 600;
  }
  .summary {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
    padding: 12px;
    margin-top: auto;
    background: var(--bg);
    font-size: 12px;
  }
  .quit {
    align-self: flex-start;
  }
  main {
    overflow: auto;
    position: relative;
  }
  .offline {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 12px;
    margin: 16px 28px 0;
    padding: 12px 14px;
    border-radius: var(--radius);
    background: var(--danger-soft);
    border: 1px solid var(--danger);
  }
  .offline code {
    font-family: var(--mono);
    font-size: 12.5px;
    user-select: text;
  }
  .offline .btn {
    margin-left: auto;
  }
  .loading {
    display: grid;
    place-items: center;
    height: 100%;
  }
  .toasts {
    position: fixed;
    right: 18px;
    bottom: 18px;
    z-index: 100;
    display: flex;
    flex-direction: column;
    gap: 8px;
    max-width: 420px;
  }
  .toast {
    padding: 11px 14px;
    border-radius: var(--radius);
    border: 1px solid var(--border);
    background: var(--bg-elev);
    color: var(--text);
    box-shadow: var(--shadow);
    font: inherit;
    text-align: left;
    cursor: pointer;
    animation: slide 0.18s ease-out;
  }
  .toast.ok {
    border-left: 4px solid var(--ok);
  }
  .toast.error {
    border-left: 4px solid var(--danger);
  }
  @keyframes slide {
    from {
      opacity: 0;
      transform: translateY(8px);
    }
  }
</style>
