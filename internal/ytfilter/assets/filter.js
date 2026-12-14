// Open Turkey YouTube filter (page side).
//
// Marks <html> with the rules to apply (data-ot-rules), the kind of page
// (data-ot-page) and, for pages that only exist to serve recommendations,
// data-ot-blank. filter.css does the hiding from those attributes.
//
// Every second it asks the filter (/__open-turkey/state) whether it is still
// on and which rules apply. When the filter is off, or this page is talking
// to the real YouTube again (404) or to nothing (network error), every
// attribute is removed and YouTube shows normally, without a reload.
(() => {
  "use strict";
  if (window.__openTurkeyYT) return;
  window.__openTurkeyYT = true;

  const STATE_URL = "/__open-turkey/state";
  const root = document.documentElement;
  let rules = /*OT_RULES*/[];
  let on = true;

  // Explore destinations that are channel pages (Music, Sports, News).
  const DESTINATIONS = new Set([
    "UC-9-kyTW8ZkZNDHQJ6FgpwQ",
    "UCEgdi0XIXXZ-qJOFPf4JSKw",
    "UCYfdidRxbB8Qhf0Nx7ioOYw",
    "UC4R8DWoMoI7CAwX8_LjQHig",
    "UCrpQ4p1Ql_hG8rKXIKM1MOQ",
    "UCtFRv9O2AHqOZjjynzrv-xg",
    "UCOpNcN46UbXVtpKMrmU4Abg",
    "UCkYQyvc_i9hXEo4xic9Hh2g",
  ]);
  // /feed/* pages that are the user's own lists, not recommendations.
  const OWN_FEEDS = /^\/feed\/(history|playlists|library|you|channels|downloads|clips)(\/|$)/;

  function pageType(path) {
    if (path === "/" || path === "") return "home";
    if (path.startsWith("/shorts")) return "shorts";
    if (path === "/watch" || path.startsWith("/live/")) return "watch";
    if (path === "/results") return "results";
    if (path === "/playlist") return "playlist";
    if (path === "/feed/subscriptions") return "subscriptions";
    if (OWN_FEEDS.test(path)) return "library";
    if (path.startsWith("/feed/") || path === "/gaming" || path.startsWith("/gaming/") ||
        path === "/podcasts" || path.startsWith("/hashtag/")) return "explore";
    const m = path.match(/^\/channel\/(UC[\w-]{22})/);
    if (m && DESTINATIONS.has(m[1])) return "explore";
    if (/^\/(@|channel\/|c\/|user\/)/.test(path)) return "channel";
    return "other";
  }

  // Page type → the rule that blanks it.
  const BLANKED_BY = { home: "home", subscriptions: "subscriptions", explore: "explore", shorts: "shorts" };

  function apply() {
    if (!on || rules.length === 0) {
      root.removeAttribute("data-ot-rules");
      root.removeAttribute("data-ot-page");
      root.removeAttribute("data-ot-blank");
      root.removeAttribute("data-ot-list");
      root.removeAttribute("data-ot-mix");
      return;
    }
    const page = pageType(location.pathname);
    root.setAttribute("data-ot-rules", rules.join(" "));
    root.setAttribute("data-ot-page", page);
    const rule = BLANKED_BY[page];
    if (rule && rules.includes(rule)) root.setAttribute("data-ot-blank", page);
    else root.removeAttribute("data-ot-blank");
    // A playlist the user chose keeps its next button and autoplay; a
    // YouTube Mix (list=RD…) is a recommendation like any other.
    const list = new URLSearchParams(location.search).get("list") || "";
    root.toggleAttribute("data-ot-list", list !== "" && !list.startsWith("RD"));
    root.toggleAttribute("data-ot-mix", list.startsWith("RD"));
    if (rules.includes("shorts")) scheduleTagging();

    // A Short opened from inside YouTube: play it as a normal video.
    if (rules.includes("shorts")) {
      const s = location.pathname.match(/^\/shorts\/([\w-]{6,})/);
      if (s) location.replace("/watch?v=" + s[1]);
    }
  }

  // Some controls can only be told apart by their text (the "Shorts" filter
  // chip above search results). They get a data-ot-shorts attribute.
  let tagTimer = 0;
  function tagShortsChips() {
    tagTimer = 0;
    for (const t of document.querySelectorAll(".ytChipShapeText, yt-formatted-string#text")) {
      if (t.textContent.trim() !== "Shorts") continue;
      const chip = t.closest("yt-chip-cloud-chip-renderer, chip-view-model, chip-shape");
      if (chip) chip.setAttribute("data-ot-shorts", "");
    }
  }
  function scheduleTagging() {
    if (!tagTimer) tagTimer = setTimeout(tagShortsChips, 300);
  }
  new MutationObserver(() => {
    if (on && rules.includes("shorts")) scheduleTagging();
  }).observe(root, { childList: true, subtree: true });

  // YouTube is a single-page app: follow its navigation.
  for (const fn of ["pushState", "replaceState"]) {
    const orig = history[fn];
    history[fn] = function () {
      const r = orig.apply(this, arguments);
      apply();
      return r;
    };
  }
  window.addEventListener("popstate", apply);
  document.addEventListener("yt-navigate-start", apply);
  document.addEventListener("yt-navigate-finish", apply);

  async function poll() {
    let next = 1000;
    try {
      const r = await fetch(STATE_URL, { cache: "no-store", credentials: "omit" });
      if (r.status === 404) {
        // The real YouTube: the filter is gone for this page. Stop asking.
        on = false;
        next = 0;
      } else if (!r.ok) {
        throw new Error(String(r.status));
      } else {
        const s = await r.json();
        on = !!s.active;
        rules = Array.isArray(s.rules) ? s.rules : [];
      }
    } catch (e) {
      on = false;
      next = 3000;
    }
    apply();
    if (next) setTimeout(poll, next);
  }

  apply();
  setTimeout(poll, 1000);
})();
