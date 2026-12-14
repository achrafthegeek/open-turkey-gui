<script lang="ts">
  import { ui, run, openBlock } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import type { Block, BlockSummary, Schedule } from "../lib/types";
  import { formatClock, formatRemaining, formatTime } from "../lib/format";
  import { YOUTUBE_BLOCK, displayName, isBuiltin, youtubeLabel } from "../lib/youtube";

  const CHIP_LIMIT = 14;

  // Sessions running now: locked first, then the ones ending soonest.
  const active = $derived(
    (ui.status?.blocks ?? [])
      .filter((b) => b.active)
      .sort(
        (a, b) =>
          Number(b.locked) - Number(a.locked) ||
          expiry(a) - expiry(b) ||
          displayName(a.name).localeCompare(displayName(b.name)),
      ),
  );
  const lockedCount = $derived(active.filter((b) => b.locked).length);
  const filter = $derived(ui.status?.filter);

  function expiry(b: BlockSummary): number {
    return b.expiresAt ? new Date(b.expiresAt).getTime() : Number.POSITIVE_INFINITY;
  }

  // Full lists (sites, apps, rules) of the active blocks. The status only has
  // counts, so they're fetched again whenever the set of sessions changes.
  let details = $state<Record<string, Block>>({});
  let schedules = $state<Schedule[]>([]);
  let seq = 0;
  const activeKey = $derived(
    active.map((b) => `${b.name}:${b.siteCount}:${b.appCount}:${b.youtubeCount}:${b.locked}`).join("|"),
  );

  $effect(() => {
    void activeKey;
    void ui.scheduleRev;
    load();
  });

  async function load() {
    const mine = ++seq;
    const names = active.map((b) => b.name);
    const [blocks, sch] = await Promise.all([
      Promise.all(names.map((n) => api.getBlock(n).catch(() => null))),
      api.schedules().catch(() => null),
    ]);
    if (mine !== seq) return;
    const next: Record<string, Block> = {};
    for (const b of blocks) if (b) next[b.name] = b;
    details = next;
    if (sch) schedules = sch;
  }

  function unique(pick: (b: Block) => string[]): number {
    const set = new Set<string>();
    for (const b of active) for (const x of details[b.name] ? pick(details[b.name]) : []) set.add(x);
    return set.size;
  }
  const siteTotal = $derived(unique((b) => b.sites));
  const appTotal = $derived(unique((b) => b.apps));

  function endsLabel(iso: string): string {
    const end = new Date(iso);
    const now = new Date(ui.now);
    const days = Math.round((startOfDay(end) - startOfDay(now)) / 86_400_000);
    if (days === 0) return `ends ${formatTime(iso)}`;
    if (days === 1) return `ends tomorrow ${formatTime(iso)}`;
    return `ends ${end.toLocaleDateString([], { weekday: "short", day: "numeric", month: "short" })} ${formatTime(iso)}`;
  }

  function startOfDay(d: Date): number {
    return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  }

  // The next start of every schedule within a week, soonest first.
  interface Upcoming {
    s: Schedule;
    at: Date;
  }
  const upcoming = $derived.by(() => {
    const now = new Date(ui.now);
    const list: Upcoming[] = [];
    for (const s of schedules) {
      for (let d = 0; d <= 7; d++) {
        const day = new Date(now.getFullYear(), now.getMonth(), now.getDate() + d);
        const bit = 1 << ((day.getDay() + 6) % 7); // bit 0 = Monday
        if (!(s.days & bit)) continue;
        const at = new Date(day.getTime() + s.startMin * 60_000);
        if (at.getTime() <= now.getTime()) continue;
        list.push({ s, at });
        break;
      }
    }
    return list.sort((a, b) => a.at.getTime() - b.at.getTime()).slice(0, 6);
  });

  function dayLabel(at: Date): string {
    const d = Math.round((startOfDay(at) - startOfDay(new Date(ui.now))) / 86_400_000);
    if (d === 0) return "Today";
    if (d === 1) return "Tomorrow";
    return at.toLocaleDateString([], { weekday: "long" });
  }

  function chips(list: string[]): { shown: string[]; more: number } {
    return { shown: list.slice(0, CHIP_LIMIT), more: Math.max(0, list.length - CHIP_LIMIT) };
  }

  function open(name: string) {
    openBlock(name);
  }
</script>

<div class="page">
  <header>
    <h1>Dashboard</h1>
    <p class="dim">Everything that's blocked right now, and what's coming up.</p>
  </header>

  <div class="stats">
    <div class="stat card" class:hot={active.length > 0}>
      <span class="value">{active.length}</span>
      <span class="label dim">{active.length === 1 ? "session running" : "sessions running"}</span>
    </div>
    <div class="stat card" class:danger={lockedCount > 0}>
      <span class="value">{lockedCount}</span>
      <span class="label dim">locked</span>
    </div>
    <div class="stat card">
      <span class="value">{siteTotal}</span>
      <span class="label dim">{siteTotal === 1 ? "website blocked" : "websites blocked"}</span>
    </div>
    <div class="stat card">
      <span class="value">{appTotal}</span>
      <span class="label dim">{appTotal === 1 ? "app blocked" : "apps blocked"}</span>
    </div>
    <div class="stat card" class:ok={filter?.active || filter?.fullyBlocked}>
      <span class="value">
        {#if filter?.fullyBlocked}Blocked{:else if filter?.active}{filter.rules.length}{:else}Off{/if}
      </span>
      <span class="label dim">
        {#if filter?.fullyBlocked}YouTube, as a website{:else if filter?.active}YouTube {filter.rules.length === 1 ? "rule" : "rules"} on{:else}YouTube filter{/if}
      </span>
    </div>
  </div>

  {#if filter?.error}
    <div class="warn">YouTube filter problem: {filter.error}</div>
  {/if}

  <section>
    <h2>Running now</h2>
    {#if active.length === 0}
      <div class="empty card">
        <strong class="bname">Nothing is blocked right now</strong>
        <p class="dim">Start a block, or the YouTube blocker, to see it here.</p>
        <div class="row">
          <button class="btn btn-primary btn-sm" onclick={() => { ui.view = "blocks"; ui.block = null; }}>Go to Blocks</button>
          <button class="btn btn-sm" onclick={() => (ui.view = "youtube")}>Go to YouTube</button>
        </div>
      </div>
    {:else}
      <div class="sessions">
        {#each active as b (b.name)}
          {@const d = details[b.name]}
          {@const left = b.expiresAt ? new Date(b.expiresAt).getTime() - ui.now : null}
          <article class="session card" class:locked={b.locked}>
            <div class="head">
              <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
              <div class="title" onclick={() => open(b.name)}>
                {#if b.locked}
                  <span class="badge badge-locked"><span class="dot"></span>Locked</span>
                {:else}
                  <span class="badge badge-active"><span class="dot"></span>Active</span>
                {/if}
                <span class="bname">{#if b.name === YOUTUBE_BLOCK}▶&nbsp;{/if}{displayName(b.name)}</span>
              </div>

              <div class="time">
                {#if left !== null}
                  <span class="mono big">{formatRemaining(left)}</span>
                  <span class="faint">left · {endsLabel(b.expiresAt!)}</span>
                {:else if b.locked}
                  <span class="big">Until unlocked</span>
                  <span class="faint">no time limit</span>
                {:else}
                  <span class="big">Until stopped</span>
                {/if}
              </div>

              <div class="actions">
                {#if b.locked}
                  <button class="btn btn-danger btn-sm" onclick={() => (ui.unlockDialog = b.name)}>Unlock…</button>
                {:else}
                  <button class="btn btn-sm" onclick={() => run(() => api.stop(b.name), `Stopped “${displayName(b.name)}”`)}>Stop</button>
                {/if}
                <button class="btn btn-ghost btn-sm" onclick={() => open(b.name)}>Open</button>
              </div>
            </div>

            {#if d}
              <div class="lists">
                {#if d.sites.length}
                  {@const c = chips(d.sites)}
                  <div class="list">
                    <span class="kind faint">Websites</span>
                    <div class="chips">
                      {#each c.shown as s (s)}<span class="chip static">{s}</span>{/each}
                      {#if c.more}<span class="more faint">+{c.more} more</span>{/if}
                    </div>
                  </div>
                {/if}
                {#if d.apps.length}
                  {@const c = chips(d.apps)}
                  <div class="list">
                    <span class="kind faint">Apps</span>
                    <div class="chips">
                      {#each c.shown as a (a)}<span class="chip static mono">{a}</span>{/each}
                      {#if c.more}<span class="more faint">+{c.more} more</span>{/if}
                    </div>
                  </div>
                {/if}
                {#if d.youtube.length}
                  <div class="list">
                    <span class="kind faint">YouTube</span>
                    <div class="chips">
                      {#each d.youtube as r (r)}<span class="chip static">{youtubeLabel(r)}</span>{/each}
                    </div>
                  </div>
                {/if}
              </div>
            {:else}
              <div class="faint small">
                {b.siteCount} websites · {b.appCount} apps{b.youtubeCount ? ` · ${b.youtubeCount} YouTube rules` : ""}
              </div>
            {/if}
          </article>
        {/each}
      </div>
    {/if}
  </section>

  <section>
    <div class="section-head">
      <h2>Coming up</h2>
      <button class="btn btn-ghost btn-sm" onclick={() => (ui.view = "schedules")}>All schedules</button>
    </div>
    {#if upcoming.length === 0}
      <p class="faint small">No scheduled sessions in the next week.</p>
    {:else}
      <div class="upcoming card">
        {#each upcoming as u (u.s.id)}
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <div class="up" onclick={() => open(u.s.block)}>
            <span class="when">{dayLabel(u.at)}</span>
            <span class="mono">{formatClock(u.s.startMin)}–{formatClock(u.s.endMin)}</span>
            <span class="who">{isBuiltin(u.s.block) ? "▶ " : ""}{displayName(u.s.block)}</span>
            {#if u.s.locked}
              <span class="badge badge-locked"><span class="dot"></span>Locked</span>
            {:else}
              <span class="badge">Unlocked</span>
            {/if}
          </div>
        {/each}
      </div>
    {/if}
  </section>
</div>

<style>
  .page {
    display: flex;
    flex-direction: column;
    gap: 26px;
    padding: 28px;
    max-width: 1100px;
  }
  header p {
    margin-top: 4px;
  }
  .stats {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
    gap: 12px;
  }
  .stat {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 14px 16px;
  }
  .value {
    font-size: 26px;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
    line-height: 1.1;
  }
  .label {
    font-size: 12.5px;
  }
  .stat.hot .value {
    color: var(--accent);
  }
  .stat.danger .value {
    color: var(--danger);
  }
  .stat.ok .value {
    color: var(--ok);
  }
  .warn {
    padding: 10px 14px;
    border-radius: var(--radius);
    border: 1px solid var(--danger);
    background: var(--danger-soft);
  }
  section {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .section-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .sessions {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .session {
    display: flex;
    flex-direction: column;
    gap: 14px;
    padding: 16px 18px;
    border-color: color-mix(in srgb, var(--accent) 55%, var(--border));
  }
  .session.locked {
    border-color: color-mix(in srgb, var(--danger) 55%, var(--border));
  }
  .head {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
    align-items: center;
    gap: 18px;
  }
  .title {
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 0;
    cursor: pointer;
  }
  .bname {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 16px;
    font-weight: 650;
    color: var(--text);
  }
  .time {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    font-size: 12.5px;
  }
  .big {
    font-size: 20px;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: var(--text);
  }
  .actions {
    display: flex;
    gap: 6px;
  }
  .lists {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding-top: 12px;
    border-top: 1px solid var(--border);
  }
  .list {
    display: grid;
    grid-template-columns: 76px 1fr;
    align-items: start;
    gap: 10px;
  }
  .kind {
    padding-top: 5px;
    font-size: 12px;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .chip.static {
    display: inline-flex;
    align-items: center;
    height: 26px;
    padding: 0 10px;
    color: var(--text);
    cursor: default;
  }
  .more {
    align-self: center;
    font-size: 12.5px;
  }
  .small {
    font-size: 13px;
  }
  .empty {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 6px;
    padding: 22px;
  }
  .row {
    display: flex;
    gap: 8px;
    margin-top: 8px;
  }
  .upcoming {
    display: flex;
    flex-direction: column;
    padding: 4px 0;
  }
  .up {
    display: grid;
    grid-template-columns: 110px 110px minmax(0, 1fr) auto;
    align-items: center;
    gap: 12px;
    padding: 9px 16px;
    cursor: pointer;
  }
  .up + .up {
    border-top: 1px solid var(--border);
  }
  .up:hover {
    background: var(--bg-elev-2);
  }
  .when {
    font-weight: 600;
  }
  .who {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
