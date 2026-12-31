<script lang="ts">
  import { ui, run, toast } from "../lib/state.svelte";
  import { api } from "../lib/api";
  import { toUiError } from "../lib/errors";

  const redirect = $derived(ui.status?.redirect);

  let input = $state("");
  let busy = $state(false);

  async function add(e: SubmitEvent) {
    e.preventDefault();
    // Only whitespace separates links: commas and semicolons are valid in URLs.
    const items = input.split(/\s+/).filter(Boolean);
    if (!items.length) return;
    busy = true;
    await run(async () => {
      try {
        await api.addRedirectURLs(items);
        input = "";
      } catch (err) {
        // The daemon says which address is wrong: more useful than the generic text.
        const { code, raw } = toUiError(err);
        if (code !== "invalid") throw err;
        toast(raw, "error");
      }
    });
    busy = false;
  }

  async function setRandom(e: Event & { currentTarget: HTMLInputElement }) {
    const el = e.currentTarget;
    const on = el.checked;
    busy = true;
    if (!(await run(() => api.setRedirectRandom(on)))) el.checked = !on;
    busy = false;
  }
</script>

<div class="page">
  <header>
    <h1>Redirect</h1>
    <p class="dim">Opening a blocked website takes you to one of your own links instead of an error page.</p>
  </header>

  <div class="status card" class:on={redirect?.active} class:err={!!redirect?.error}>
    {#if !ui.connected}
      <span class="badge badge-locked"><span class="dot"></span>Service offline</span>
      <span class="dim">The redirect runs inside the Open Turkey service.</span>
    {:else if !redirect}
      <span class="badge"><span class="dot"></span>Unavailable</span>
      <span class="dim">The running service is too old for this page. Run <code>./install.sh --with-gui</code> to update it.</span>
    {:else if redirect.error}
      <span class="badge badge-locked"><span class="dot"></span>Couldn't start</span>
      <span class="dim">Websites are still blocked, without the redirect: {redirect.error}</span>
    {:else if redirect.active}
      <span class="badge badge-active"><span class="dot"></span>Redirecting</span>
      <span class="dim">Blocked websites lead to your links.</span>
    {:else if redirect.urls.length === 0}
      <span class="badge"><span class="dot"></span>Off</span>
      <span class="dim">Add a link to switch it on. Until then, blocked websites just don't load.</span>
    {:else if redirect.skipped.length === redirect.urls.length}
      <span class="badge"><span class="dot"></span>Off</span>
      <span class="dim">Every link is on a website that is blocked right now. Add one that isn't.</span>
    {:else}
      <span class="badge"><span class="dot"></span>Ready</span>
      <span class="dim">Starts with the next block that has websites.</span>
    {/if}
  </div>

  {#if redirect}
    <section class="card">
      <label class="toggle">
        <input type="checkbox" class="switch" checked={redirect.random} disabled={busy} onchange={setRandom} />
        <span>
          <strong>Random link</strong>
          <span class="faint small">
            {redirect.random
              ? "Each blocked visit goes to a random link from the list."
              : "Each blocked visit goes to the next link in the list."}
          </span>
        </span>
      </label>
    </section>

    <section class="card">
      <div class="sec-head">
        <h3>Links</h3>
        <span class="faint">{redirect.urls.length}</span>
      </div>
      <form onsubmit={add}>
        <input class="input" aria-label="Links to add" placeholder="duolingo.com https://en.wikipedia.org/wiki/Special:Random" bind:value={input} />
        <button class="btn btn-primary" disabled={busy || !input.trim()}>Add</button>
      </form>
      <ul>
        {#each redirect.urls as u (u)}
          <li>
            <span class="item mono">{u}</span>
            {#if redirect.skipped.includes(u)}
              <span class="badge" title="An active block covers this website">Skipped: blocked now</span>
            {/if}
            <button class="btn btn-ghost icon-btn" title="Remove" aria-label="Remove {u}" onclick={() => run(() => api.removeRedirectURLs([u]))}>✕</button>
          </li>
        {:else}
          <li class="none faint">No links yet</li>
        {/each}
      </ul>
    </section>
  {/if}

  <details class="how">
    <summary class="dim">Good to know</summary>
    <ul class="dim">
      <li>
        Each blocked website is redirected with and without “www.”. Other subdomains, such as old.reddit.com, are
        blocked without a redirect; add them to the block as websites of their own to redirect them too.
      </li>
      <li>
        Browsers accept the redirect through a temporary certificate limited to the blocked websites. It is removed
        when the block ends. Nothing is written to your browser profiles.
      </li>
      <li>If Firefox still shows its own “blocked” page, restart it: it only reads its policies when it starts.</li>
      <li>Snap and Flatpak browsers show a certificate error instead of redirecting. The website stays blocked.</li>
    </ul>
  </details>
</div>

<style>
  .page {
    padding: 28px;
    max-width: 960px;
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
  section {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 16px;
  }
  .toggle {
    display: flex;
    align-items: center;
    gap: 12px;
    cursor: pointer;
  }
  .toggle strong {
    display: block;
    font-weight: 600;
  }
  .small {
    font-size: 12.5px;
  }
  .sec-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }
  form {
    display: flex;
    gap: 6px;
  }
  form .input {
    flex: 1;
  }
  section ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  section li {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 5px 6px 5px 10px;
    border-radius: 6px;
  }
  section li:hover {
    background: var(--bg-elev-2);
  }
  .item {
    flex: 1;
    min-width: 0;
    font-size: 13px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    user-select: text;
  }
  section .none {
    padding: 10px;
  }
  section .none:hover {
    background: none;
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
