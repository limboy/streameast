import { expect, test } from "bun:test";

const script = await Bun.file(new URL("../streameast.js", import.meta.url)).text();
const run = new Function("document", "location", "MutationObserver", "teams", "window", `(${script})(teams)`);
const link = new URL("https://golygoals.com/us/us.html?p=us&d=golygoals.com&id=6785&ref=streamseast.club");

function row(tag: string, title: string, url = link) {
  return {
    querySelector(selector: string) {
      if (selector === ".row-tag") return { textContent: tag };
      if (selector === ".row-name") return { textContent: title };
      if (selector === "a.row-link") return url;
    },
  };
}

// StreamEast replaces the initial loading message with all rows in one update.
function listing(teams: string[], rows: ReturnType<typeof row>[]) {
  let navigate = "";
  const panel = { style: {}, textContent: "", append() {} };
  let render!: () => void;
  const list = { textContent: "Loading matches…", querySelectorAll: () => [] as typeof rows };
  const document = {
    addEventListener(_name: string, fn: () => void) { fn(); },
    createElement: (tag: string) => tag === "div" ? panel : { style: {} },
    body: { append() {} },
    querySelector: (selector: string) => selector === "#seMatches" ? list : null,
  };
  class Observer {
    constructor(fn: () => void) { render = fn; }
    observe() {}
    disconnect() {}
  }
  const location = { pathname: "/", replace(url: string) { navigate = url; } };
  const window = {} as { top?: unknown };
  window.top = window;
  run(document, location, Observer, teams, window);
  expect(navigate).toBe("");
  list.querySelectorAll = () => rows;
  list.textContent = "";
  render();
  return { navigate, message: panel.textContent };
}

test("embedded players get click protection without the listing or top-level layout", () => {
  const sheets: { textContent: string }[] = [];
  const document = {
    addEventListener(_name: string, fn: () => void) { fn(); },
    createElement: () => ({ textContent: "" }),
    head: { append(style: { textContent: string }) { sheets.push(style); } },
  };
  const frame = { top: {}, open: () => "popup" };
  run(document, { pathname: "/frame.html" }, null, ["Utah Jazz", "New York Knicks"], frame);
  expect(frame.open()).toBeNull();
  expect(sheets).toHaveLength(1);
  expect(sheets[0].textContent).toContain("div:empty");
  expect(sheets[0].textContent).toContain("pointer-events: none !important");
  expect(sheets[0].textContent).not.toContain("#streamTabs");
});

test("selects both NBA teams in either order, including LA aliases", () => {
  const teams = ["LA Clippers", "New York Knicks"];
  const other = new URL("https://example.org/us/us.html");
  for (const title of ["🔥 Los Angeles Clippers vs New York Knicks", "New York Knicks at Los Angeles Clippers"]) {
    const result = listing(teams, [
      row("BKB", title, other),
      row("NBA", "LA Clippers vs Brooklyn Nets", other),
      row("NBA", title),
    ]);
    expect(result.navigate).toBe(link.href);
  }
});

test("missing matchup or link offers retry without opening another game", () => {
  for (const rows of [
    [row("NBA", "Utah Jazz vs Phoenix Suns")],
    [row("NBA", "Utah Jazz vs New York Knicks", new URL("https://streamseast.club/#"))],
    [],
  ]) {
    const result = listing(["Utah Jazz", "New York Knicks"], rows);
    expect(result.navigate).toBe("");
    expect(result.message).toContain("Try again");
  }
});
