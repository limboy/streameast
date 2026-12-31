// Each cross-origin frame needs its own hit-testing rule. Only the top
// document should select a game or change the player layout.
(function streamEast(teams) {
  const embedded = window !== window.top;
  if (embedded || location.pathname === "/us/us.html") {
    // A popup on mousedown can take the gesture before the control gets
    // its click, even when the native window handler denies the popup.
    window.open = () => null;

    document.addEventListener("DOMContentLoaded", () => {
      // The page and its embeds insert empty, maximum-z-index divs above
      // the controls. CSS also covers replacements after a feed switch,
      // preserving the original user gesture for playback and audio.
      const style = document.createElement("style");
      style.textContent = `
        div:empty[style*="2147483647"]:is([style*="absolute"], [style*="fixed"]):not([role], [tabindex], [aria-label]) {
          pointer-events: none !important;
        }
      `;

      // Keep the provider's stream buttons and fullscreen control above the video.
      if (!embedded) style.textContent += `
        .se-match-card:has(#liveIframe) {
          position: fixed; inset: 0; max-width: none; z-index: 10000; display: flex; flex-direction: column;
          background: #0b0d12; border: 0; border-radius: 0; padding: 0; margin: 0;
        }
        .se-match-card:has(#liveIframe) > :not(#streamTabs, .se-player) { display: none !important }
        #streamTabs { background: white; padding: 8px; flex-wrap: nowrap; overflow-x: auto; flex-shrink: 0 }
        #streamTabs > * { flex-shrink: 0 }
        .se-player { flex: 1; border: 0; border-radius: 0 }
        #playerWrap:has(#liveIframe) { height: 100%; padding: 0 }
      `;
      document.head.append(style);
    });
    return;
  }

  function normalize(name) {
    return name.trim().toLowerCase().replace(/^🔥\s*/, "").replace(/\s+/g, " ").replace(/^los angeles /, "la ");
  }

  const [away, home] = teams.map(normalize);
  function matches(row) {
    if (row.querySelector(".row-tag")?.textContent.trim() !== "NBA") return false;
    const title = row.querySelector(".row-name")?.textContent ?? "";
    const names = title.split(/\s+(?:vs\.?|at|@)\s+/i).map(normalize);
    return names.length === 2 && (
      (names[0] === home && names[1] === away) || (names[0] === away && names[1] === home)
    );
  }

  document.addEventListener("DOMContentLoaded", () => {
    const panel = document.createElement("div");
    panel.style.cssText = "position:fixed;inset:0;z-index:2147483647;display:grid;place-content:center;justify-items:center;gap:16px;background:#0b0d12;color:white;font:15px system-ui";
    panel.textContent = "Looking for this game on StreamEast…";
    document.body.append(panel);

    const list = document.querySelector("#seMatches");
    const observer = new MutationObserver(findGame);
    const timer = setTimeout(() => fail("StreamEast didn’t load. Try again or attach a custom stream URL."), 15000);
    function fail(message) {
      observer.disconnect();
      clearTimeout(timer);
      panel.textContent = message;
      const retry = document.createElement("button");
      retry.textContent = "Retry";
      retry.style.cssText = "padding:8px 18px;border-radius:8px;cursor:pointer;background:white;color:#111";
      retry.onclick = () => location.reload();
      panel.append(retry);
    }

    function findGame() {
      const rows = Array.from(list.querySelectorAll(".match-row"));
      if (!rows.length && /loading/i.test(list.textContent)) return;
      if (!rows.length && /could not load/i.test(list.textContent)) {
        fail("StreamEast couldn’t load its games. Try again later.");
        return;
      }
      const match = rows.find(matches);
      const link = match?.querySelector("a.row-link");
      if (!link || link.protocol !== "https:" || link.pathname !== "/us/us.html") {
        fail("This game isn’t listed on StreamEast yet. Try again closer to tipoff.");
        return;
      }
      observer.disconnect();
      location.replace(link.href);
    }

    if (list) {
      observer.observe(list, { childList: true, subtree: true });
      findGame();
    } else {
      fail("Couldn’t find the StreamEast NBA listing.");
    }
  });
})
