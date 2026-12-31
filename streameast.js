// Injected into the top frame only. The listing and player are both web
// pages, so let the site load the video and handle its own stream switches.
(function streamEast(teams) {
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
    if (location.pathname === "/us/us.html") {
      // Keep the provider's stream buttons and fullscreen control above the video.
      const style = document.createElement("style");
      style.textContent = `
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
      return;
    }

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
