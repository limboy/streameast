// NBA is generated from the Go code by `mygo generate`.
import { NBA, type Game, type GameDetail, type Leader, type ScheduledGame, type Team } from "./mygo";

const $ = <T extends HTMLElement>(selector: string) => document.querySelector<T>(selector)!;

const el = <K extends keyof HTMLElementTagNameMap>(tag: K, className = "", text = "") => {
  const e = document.createElement(tag);
  if (className) e.className = className;
  if (text) e.textContent = text;
  return e;
};

const startTime = (game: Game) =>
  new Date(game.start * 1000).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });

// The team's logo, in its light or dark version as the system's theme is.
function logo(t: Team, className: string) {
  const picture = el("picture");
  if (t.logoDark && t.logoDark !== t.logo) {
    const dark = el("source");
    dark.media = "(prefers-color-scheme: dark)";
    dark.srcset = t.logoDark;
    picture.append(dark);
  }
  const img = el("img", className);
  img.alt = "";
  if (t.logo) img.src = t.logo;
  img.onerror = () => img.classList.add("missing");
  picture.append(img);
  return picture;
}

function teamName(t: Team) {
  const name = el("span", "team-name", t.short || t.name);
  if (t.standing) name.append(" ", el("span", "team-standing muted", `(${t.standing})`));
  return name;
}

function team(t: Team, side: string) {
  const row = el("div", `team ${side}`);
  row.append(logo(t, "logo"), teamName(t), el("span", "score", t.score));
  return row;
}

function detailsButton(game: Game) {
  const b = el("button", "game-details");
  b.type = "button";
  b.title = "Game details";
  b.setAttribute("aria-label", `Game details: ${game.away.name} @ ${game.home.name}`);
  b.innerHTML =
    '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M3 13V9"/><path d="M8 13V5"/><path d="M13 13V2"/></svg>';
  b.onclick = () => openDetail(game);
  return b;
}

function isPinned(game: Game) {
  return pinnedPath !== "" && game.path === pinnedPath;
}

function setPinButtonState(b: HTMLButtonElement, on: boolean) {
  b.classList.toggle("on", on);
  b.setAttribute("aria-pressed", String(on));
  const label = on ? "Unpin from menu bar" : "Pin live score to menu bar";
  b.title = label;
  b.setAttribute("aria-label", label);
}

function pinButton(game: Game) {
  const b = el("button", "game-pin");
  b.type = "button";
  b.dataset.path = game.path;
  b.innerHTML =
    '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 17v5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/></svg>';
  b.onclick = () => togglePin(game);
  setPinButtonState(b, isPinned(game));
  return b;
}

function updatePinButtons() {
  for (const b of document.querySelectorAll<HTMLButtonElement>(".game-pin")) {
    setPinButtonState(b, b.dataset.path === pinnedPath && pinnedPath !== "");
  }
}

// Backend-initiated unpins (tray menu, game over, lost game) do not reach the
// page, so re-read the pinned game when the user comes back to it.
async function syncPin() {
  if (pinBusy) return;
  const rev = pinRevision;
  try {
    const settings = await NBA.settings();
    if (rev !== pinRevision || pinBusy) return;
    pinnedPath = settings?.pinned?.path ?? "";
    updatePinButtons();
  } catch {}
}

async function togglePin(game: Game) {
  if (pinBusy) return;
  pinBusy = true;
  pinRevision++;
  const unpin = isPinned(game);
  try {
    const settings = unpin ? await NBA.unpin() : await NBA.pin(game);
    pinnedPath = settings.pinned?.path ?? "";
    $("#error").hidden = true;
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    $("#error").textContent = `Couldn't ${unpin ? "unpin" : "pin"} the game: ${message}`;
    $("#error").hidden = false;
  } finally {
    pinBusy = false;
    pinRevision++;
    updatePinButtons();
  }
}

function card(game: Game) {
  const state = game.live ? " live" : game.final ? " final" : "";
  const c = el("div", "game" + state);
  const action = el("button", "game-main");
  action.type = "button";
  action.title = game.final
    ? `Final: ${game.away.name} ${game.away.score} – ${game.home.score} ${game.home.name}`
    : !game.path ? "Stream unavailable"
    : game.pro ? `${game.away.name} @ ${game.home.name}: no free stream, Pro members only`
    : `Watch ${game.away.name} @ ${game.home.name}`;
  action.disabled = !game.final && !game.path;
  action.onclick = () => (game.final ? openDetail(game) : NBA.watch(game));
  const head = el("div", "head");
  if (game.live) {
    head.append(el("span", "pill", "LIVE"), el("span", "status", game.status));
  } else if (game.final) {
    head.append(el("span", "pill final", "FINAL"));
    // "Final/OT" is worth saying; plain "Final" would just repeat the pill.
    if (game.status && game.status !== "Final") head.append(el("span", "status", game.status));
  } else {
    head.append(el("span", "status", startTime(game)));
  }
  action.append(head);
  if (game.round) action.append(el("span", "game-round muted", game.round));
  action.append(team(game.away, "away"), team(game.home, "home"));
  if (!game.final && !game.path) action.append(el("span", "stream-status muted", "Stream unavailable"));
  if (!game.final && game.path && game.pro) {
    const note = el("span", "stream-status muted");
    note.append(el("span", "pill pro", "PRO"), " No free stream");
    action.append(note);
  }
  c.append(action);
  // A live game's card starts the stream, so its details and menu bar pin
  // open from their own buttons.
  if (game.live) {
    const tools = el("div", "game-tools");
    if (game.path) tools.append(pinButton(game));
    tools.append(detailsButton(game));
    c.append(tools);
  }
  return c;
}

// A heading and its grid of cards, for one slice of today's games.
function gameGroup(title: string, games: Game[]) {
  if (!games.length) return null;
  const section = el("section", "group");
  const head = el("h2", "group-title");
  head.append(el("span", "", title), el("span", "count muted", String(games.length)));
  const grid = el("div", "grid");
  grid.append(...games.map(card));
  section.append(head, grid);
  return section;
}

const SCHEDULE_DAYS = 3;

const detailOverlay = $<HTMLDialogElement>("#detail");
const detailBody = $<HTMLDivElement>("#detail-body");

const gameDate = (start: number) =>
  new Date(start * 1000).toLocaleString([], {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });

function detailSide(t: Team, side: "away" | "home") {
  const box = el("div", `dside ${side}`);
  const name = teamName(t);
  name.title = t.name;
  box.append(logo(t, "logo big"), name, el("span", "dscore", t.score));
  return box;
}

function lineScore(d: GameDetail) {
  const table = el("table", "linescore");
  const head = el("thead");
  const headRow = el("tr");
  headRow.append(el("th", "", ""));
  for (const p of d.periods) headRow.append(el("th", "", p));
  headRow.append(el("th", "total", "T"));
  head.append(headRow);

  const body = el("tbody");
  const rows: Array<[Team, string[]]> = [
    [d.away, d.awayLine],
    [d.home, d.homeLine],
  ];
  for (const [t, line] of rows) {
    const row = el("tr");
    const name = el("td", "tname");
    const inner = el("span", "tname-inner");
    inner.append(logo(t, "logo tiny"), el("span", "", t.short || t.name));
    name.append(inner);
    row.append(name);
    for (let i = 0; i < d.periods.length; i++) row.append(el("td", "", line[i] ?? "–"));
    row.append(el("td", "total", t.score));
    body.append(row);
  }
  table.append(head, body);
  return table;
}

// ESPN's team stats: the values either side, a bar under each, longest to
// the better number.
function statBars(d: GameDetail) {
  const box = el("div", "stats");
  for (const s of d.stats) {
    const row = el("div", "stat");
    const values = el("div", "stat-values");
    values.append(el("span", "sv away", s.away), el("span", "sl", s.label), el("span", "sv home", s.home));

    const max = Math.max(s.awayValue, s.homeValue, 1);
    const bar = el("div", "stat-bar");
    for (const side of ["away", "home"] as const) {
      const half = el("div", `half ${side}`);
      const fill = el("span", `sb ${side}`);
      fill.style.width = `${((side === "away" ? s.awayValue : s.homeValue) / max) * 100}%`;
      half.append(fill);
      bar.append(half);
    }
    row.append(values, bar);
    box.append(row);
  }
  return box;
}

function leaderBox(t: Team, list: Leader[]) {
  const box = el("div", "leader-team");
  const head = el("div", "dlhead");
  head.append(logo(t, "logo small"), el("span", "", t.short || t.name));
  box.append(head);
  for (const l of list) {
    const row = el("div", "leader");
    if (l.headshot) {
      const img = el("img", "headshot");
      img.src = l.headshot;
      img.alt = "";
      img.onerror = () => img.classList.add("missing");
      row.append(img);
    }
    const info = el("div", "linfo");
    info.append(el("span", "lname", l.name), el("span", "ldetail muted", l.detail));
    const stat = el("div", "lstat");
    stat.append(el("span", "lval", l.value), el("span", "lcat muted", l.category));
    row.append(info, stat);
    box.append(row);
  }
  return box;
}

function renderDetail(d: GameDetail, game: Game) {
  const root = el("div", "detail-content");
  if (d.away.color) root.style.setProperty("--away-color", d.away.color);
  if (d.home.color) root.style.setProperty("--home-color", d.home.color);

  const meta = el("div", "dmeta");
  if (d.live) {
    const state = el("div", "dstatus live");
    state.append(el("span", "pill", "LIVE"));
    if (d.status) state.append(el("span", "dstatus-text", d.status));
    meta.append(state);
  } else if (d.status || d.final) {
    meta.append(el("span", "dstatus", d.status || "Final"));
  }
  if (d.start) meta.append(el("span", "dwhen", gameDate(d.start)));
  if (d.venue) meta.append(el("span", "dvenue", d.venue));
  // The list refreshes on its own, so the stream may have changed since opening.
  const current = latestGames.find((g) => g.id === game.id) ?? game;
  if (d.live && current.path) {
    const watch = el("button", "dwatch", "Watch stream");
    watch.type = "button";
    watch.onclick = () => {
      NBA.watch(latestGames.find((g) => g.id === game.id) ?? current);
      closeDetail();
    };
    meta.append(watch);
  }

  const head = el("div", "detail-head");
  head.append(meta, detailSide(d.away, "away"), detailSide(d.home, "home"));
  if (d.round) root.append(el("p", "detail-round game-round muted", d.round));
  root.append(head);

  if (d.periods.length) root.append(lineScore(d));

  if (d.stats.length) {
    root.append(el("h4", "", "Team Stats"), statBars(d));
  }

  if (d.awayLeaders.length || d.homeLeaders.length) {
    root.append(el("h4", "", "Top Performers"));
    const cols = el("div", "leader-cols");
    if (d.awayLeaders.length) cols.append(leaderBox(d.away, d.awayLeaders));
    if (d.homeLeaders.length) cols.append(leaderBox(d.home, d.homeLeaders));
    root.append(cols);
  }

  if (!d.periods.length && !d.stats.length && !d.awayLeaders.length) {
    root.append(
      el(
        "p",
        "muted",
        d.live
          ? "ESPN hasn't published live stats for this game yet."
          : "ESPN hasn't published the details of this game yet.",
      ),
    );
  }
  const scroller = $<HTMLElement>(".detail");
  const scrollTop = scroller.scrollTop;
  const focused = document.activeElement;
  const focusClass =
    focused instanceof HTMLElement && detailBody.contains(focused) ? focused.className : "";
  detailBody.replaceChildren(root);
  scroller.scrollTop = scrollTop;
  if (focusClass) root.querySelector<HTMLElement>("." + focusClass.split(/\s+/).join("."))?.focus();
  detailLive = d.live;
  scheduleDetailPoll();
}

let detailRequest = 0;
let detailTimer: number | undefined;
let detailGame: Game | null = null;
let detailLive = false;
let latestGames: Game[] = [];
let pinnedPath = "";
let pinRevision = 0;
let pinBusy = false;
const DETAIL_POLL_MS = 15_000;

function stopDetailPoll() {
  if (detailTimer !== undefined) {
    clearTimeout(detailTimer);
    detailTimer = undefined;
  }
}

// Live details keep their score, clock, stats and leaders fresh while open.
function scheduleDetailPoll() {
  stopDetailPoll();
  const game = detailGame;
  if (!detailLive || !detailOverlay.open || !game) return;
  const request = detailRequest;
  detailTimer = window.setTimeout(async () => {
    detailTimer = undefined;
    if (request !== detailRequest || !detailOverlay.open) return;
    try {
      const d = await NBA.detail(game);
      if (request !== detailRequest) return;
      renderDetail(d, game);
    } catch {
      // Keep the last good details, say they may be stale, and try again.
      if (request !== detailRequest) return;
      if (!detailBody.querySelector(".detail-stale")) {
        detailBody
          .querySelector(".detail-content")
          ?.prepend(el("p", "detail-stale muted", "Live updates paused – retrying…"));
      }
      scheduleDetailPoll();
    }
  }, DETAIL_POLL_MS);
}

async function openDetail(game: Game) {
  const request = ++detailRequest;
  stopDetailPoll();
  detailGame = game;
  detailLive = false;
  if (!detailOverlay.open) detailOverlay.showModal();
  document.body.classList.add("detail-open");
  $<HTMLElement>(".detail").scrollTop = 0;
  detailBody.replaceChildren(el("p", "muted loading", "Loading game details…"));
  try {
    const d = await NBA.detail(game);
    if (request !== detailRequest) return;
    renderDetail(d, game);
  } catch (err) {
    if (request !== detailRequest) return;
    detailBody.replaceChildren(
      el("p", "error", `Couldn't load the details: ${err instanceof Error ? err.message : err}`),
    );
  }
}

function closeDetail() {
  detailRequest++;
  stopDetailPoll();
  detailGame = null;
  detailLive = false;
  detailOverlay.close();
  document.body.classList.remove("detail-open");
  detailBody.replaceChildren();
}

$("#detail-close").addEventListener("click", closeDetail);
detailOverlay.addEventListener("click", (e) => {
  if (e.target === detailOverlay) closeDetail();
});
detailOverlay.addEventListener("cancel", (e) => {
  e.preventDefault();
  closeDetail();
});

const dayKey = (d: Date) => `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;

function scheduleRow(game: ScheduledGame) {
  const row = el("div", "match");
  const side = (t: Team) => {
    const s = el("span", "side");
    s.append(logo(t, "logo small"), teamName(t));
    s.title = t.name;
    return s;
  };
  row.append(
    el("span", "time", new Date(game.start * 1000).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })),
    side(game.away),
    el("span", "at muted", "@"),
    side(game.home),
    el("span", "tv muted", game.broadcasts.join(" · ")),
  );
  if (game.round) row.append(el("span", "game-round muted", game.round));
  return row;
}

// The games of the next SCHEDULE_DAYS days, by the user's own dates.
let scheduleLoading = false;
let scheduleShown = false;
async function loadSchedule() {
  if (scheduleLoading) return;
  scheduleLoading = true;
  try {
    await loadScheduleOnce();
  } finally {
    scheduleLoading = false;
  }
}

async function loadScheduleOnce() {
  const days = $("#days");
  let games: ScheduledGame[];
  try {
    games = await NBA.schedule();
  } catch (err) {
    // Keep the last good schedule on screen; a failed background poll must
    // not replace it with an error.
    if (!scheduleShown) {
      days.replaceChildren(el("p", "error", `Couldn't load the schedule: ${err instanceof Error ? err.message : err}`));
    }
    return;
  }
  scheduleShown = true;
  const groups: HTMLElement[] = [];
  const today = new Date();
  for (let i = 1; i <= SCHEDULE_DAYS; i++) {
    const day = new Date(today.getFullYear(), today.getMonth(), today.getDate() + i);
    const matches = games.filter((g) => dayKey(new Date(g.start * 1000)) === dayKey(day));
    const date = day.toLocaleDateString([], { weekday: "short", month: "short", day: "numeric" });
    const group = el("div", "day");
    const head = el("h3");
    head.append(el("span", "", i === 1 ? "Tomorrow" : day.toLocaleDateString([], { weekday: "long" })));
    head.append(el("span", "muted", ` · ${date}`));
    group.append(head);
    if (matches.length) group.append(...matches.map(scheduleRow));
    else group.append(el("p", "muted none", "No games"));
    groups.push(group);
  }
  days.replaceChildren(...groups);
}

const refreshBtn = $<HTMLButtonElement>("#refresh");
const refreshTooltip = $<HTMLSpanElement>("#refresh-tooltip");
const sourceSelect = $<HTMLSelectElement>("#source-select");
const sourceStatus = $("#source-status");
const sourceMessage = $("#source-message");
const verifyBtn = $<HTMLButtonElement>("#verify-source");

let lastRefreshed: Date | null = null;
let loadingRefreshes = 0;
let gamesLoading = false;
let gamesRequest = 0;
let refreshFailures = 0;
let sourceRevision = 0;
let verificationSite = "";
let sourceNeedsVerification = false;

function showSourceStatus(site: string, error: string, verification: boolean) {
  sourceStatus.hidden = !error;
  sourceMessage.textContent = error
    ? `${verification ? `${new URL(site).host}: complete browser verification to load streams` : error}. Scores and schedules are from ESPN.`
    : "";
  sourceMessage.title = error;
  verificationSite = error ? site : "";
  sourceNeedsVerification = verification;
  verifyBtn.hidden = !error;
  if (!verifyBtn.disabled) verifyBtn.textContent = verification ? "Verify source" : "Reconnect source";
}

function updateRefreshTooltip() {
  if (gamesLoading || loadingRefreshes > 0) {
    refreshTooltip.textContent = "Refreshing…";
    return;
  }
  if (!lastRefreshed) {
    refreshTooltip.textContent = "Not refreshed yet";
    return;
  }
  const timeStr = lastRefreshed.toLocaleTimeString([], {
    hour: "numeric",
    minute: "2-digit",
    second: "2-digit",
  });
  refreshTooltip.textContent = `Updated ${timeStr}`;
}

function setBusy(busy: boolean) {
  if (busy) {
    loadingRefreshes++;
    refreshBtn.classList.add("busy");
  } else {
    loadingRefreshes = Math.max(0, loadingRefreshes - 1);
    if (loadingRefreshes === 0) {
      refreshBtn.classList.remove("busy");
    }
  }
  updateRefreshTooltip();
}

async function refresh(force = false) {
  if (gamesLoading && !force) return;
  const request = ++gamesRequest;
  const revision = sourceRevision;
  const pinRev = pinRevision;
  gamesLoading = true;
  setBusy(true);
  try {
    // Cards are today's games: live ones, those still to come, and the ones
    // that ended. The site also lists tomorrow's, which the schedule below
    // shows instead.
    const today = dayKey(new Date());
    const result = await NBA.games();
    if (request !== gamesRequest || revision !== sourceRevision) return;
    if (pinRev === pinRevision) pinnedPath = result.pinned?.path ?? "";
    activeSite = result.site;
    if (!result.sourceError) {
      // A source check that ran before the browser was restored is stale.
      currentSources = currentSources.map((s) =>
        s.site === result.site && s.needsVerification
          ? { ...s, available: true, needsVerification: false, latency: undefined }
          : s,
      );
    }
    renderSourceOptions(currentSources, activeSite);
    showSourceStatus(result.site, result.sourceError, result.needsVerification);
    const games = result.games.filter(
      (g) => g.live || dayKey(new Date(g.start * 1000)) === today,
    );
    latestGames = result.games;
    $("#error").hidden = true;
    // The games still going, and still to come, stay apart from the ones
    // that are over, which are only there for their box score.
    const list = $("#games");
    const ongoing = games.filter((g) => !g.final);
    const finished = games.filter((g) => g.final);
    const groups = [
      gameGroup("Live & Upcoming", ongoing),
      gameGroup("Final", finished),
    ].filter((g): g is HTMLElement => g !== null);
    list.replaceChildren(...groups);
    // With nothing to watch, the schedule moves up.
    list.hidden = !games.length;
    lastRefreshed = new Date();
    refreshFailures = result.sourceError ? refreshFailures + 1 : 0;
  } catch (err) {
    if (request !== gamesRequest || revision !== sourceRevision) return;
    refreshFailures++;
    const message = err instanceof Error ? err.message : String(err);
    showSourceStatus(activeSite, message, message.includes("requires browser verification"));
    $("#error").textContent = `Couldn't load games: ${message}. Check or switch the source.`;
    $("#error").hidden = false;
  } finally {
    if (request === gamesRequest) gamesLoading = false;
    setBusy(false);
  }
}

interface SourceItem {
  site: string;
  host: string;
  latency?: number;
  available?: boolean;
  needsVerification?: boolean;
  error?: string;
}

const DEFAULT_SOURCES: SourceItem[] = [
  { site: "https://v2.streameast.ga", host: "v2.streameast.ga" },
  { site: "https://v2.streameast.ch", host: "v2.streameast.ch" },
  { site: "https://v2.thestreameast.fun", host: "v2.thestreameast.fun" },
];

let activeSite = "https://v2.streameast.ga";
let currentSources: SourceItem[] = [...DEFAULT_SOURCES];

function sourceLabel(s: SourceItem): string {
  if (s.needsVerification) return `${s.host} · verification required`;
  if (s.available === false) return `${s.host} · unavailable`;
  if (s.latency !== undefined) {
    return `${s.host} · ${s.latency} ms`;
  }
  return s.host;
}

function renderSourceOptions(sources: SourceItem[], currentSite: string) {
  if (!sources.some((s) => s.site === currentSite)) {
    sources = [...sources, { site: currentSite, host: new URL(currentSite).host }];
  }
  const existingOptions = Array.from(sourceSelect.options);
  const sameKeys =
    existingOptions.length === sources.length &&
    existingOptions.every((opt, i) => sources[i] && opt.value === sources[i]!.site);

  if (sameKeys) {
    sources.forEach((s, i) => {
      const opt = existingOptions[i];
      if (opt) opt.textContent = sourceLabel(s);
    });
  } else {
    sourceSelect.innerHTML = "";
    for (const s of sources) {
      const opt = document.createElement("option");
      opt.value = s.site;
      opt.textContent = sourceLabel(s);
      sourceSelect.appendChild(opt);
    }
  }

  for (const opt of Array.from(sourceSelect.options)) {
    try {
      if (opt.value === currentSite || new URL(opt.value).host === new URL(currentSite).host) {
        opt.selected = true;
        break;
      }
    } catch {
      if (opt.value === currentSite) {
        opt.selected = true;
        break;
      }
    }
  }
}

let testingSources = false;
async function updateSources() {
  if (testingSources) return;
  testingSources = true;
  setBusy(true);
  try {
    const domains = await NBA.domains();
    if (domains) {
      const merged: SourceItem[] = DEFAULT_SOURCES.map((def) => {
        const live = domains.find((d) => d.site === def.site || d.host === def.host);
        if (live) {
          return {
            site: live.site,
            host: live.host,
            latency: live.latency,
            available: live.available,
            needsVerification: live.needsVerification,
            error: live.error,
          };
        }
        return { ...def, available: false };
      });

      for (const d of domains) {
        if (!merged.some((m) => m.site === d.site || m.host === d.host)) {
          merged.push({
            site: d.site,
            host: d.host,
            latency: d.latency,
            available: d.available,
            needsVerification: d.needsVerification,
            error: d.error,
          });
        }
      }

      currentSources = merged;
      renderSourceOptions(currentSources, activeSite);
    }
  } catch {
    // ignore
  } finally {
    testingSources = false;
    setBusy(false);
  }
}

async function useSite(site: string) {
  sourceRevision++;
  sourceSelect.disabled = true;
  setBusy(true);
  try {
    const s = await NBA.setSite(site);
    activeSite = s.site;
    $("#error").hidden = true;
    renderSourceOptions(currentSources, activeSite);
    await refresh(true);
    return true;
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    const source = currentSources.find((s) => s.site === site);
    const verification = source?.needsVerification || message.includes("requires browser verification");
    showSourceStatus(site, message, verification);
    $("#error").textContent = `Couldn't switch to ${new URL(site).host}: ${message}`;
    $("#error").hidden = false;
    return false;
  } finally {
    sourceSelect.disabled = false;
    setBusy(false);
  }
}

verifyBtn.addEventListener("click", async () => {
  if (!verificationSite || verifyBtn.disabled) return;
  sourceRevision++;
  verifyBtn.disabled = true;
  verifyBtn.textContent = "Complete verification…";
  sourceSelect.disabled = true;
  setBusy(true);
  try {
    const settings = await NBA.verifySource(verificationSite);
    activeSite = settings.site;
    $("#error").hidden = true;
    renderSourceOptions(currentSources, activeSite);
    await refresh(true);
    await updateSources();
  } catch (err) {
    $("#error").textContent = err instanceof Error ? err.message : String(err);
    $("#error").hidden = false;
  } finally {
    verifyBtn.disabled = false;
    verifyBtn.textContent = sourceNeedsVerification ? "Verify source" : "Reconnect source";
    sourceSelect.disabled = false;
    setBusy(false);
  }
});

sourceSelect.addEventListener("change", async () => {
  const selected = sourceSelect.value;
  if (!selected || selected === activeSite) return;
  const ok = await useSite(selected);
  if (!ok) {
    renderSourceOptions(currentSources, activeSite);
  }
});

async function triggerRefresh() {
  await Promise.allSettled([refresh(), updateSources()]);
}

refreshBtn.addEventListener("click", () => {
  triggerRefresh();
});

refreshBtn.addEventListener("mouseenter", updateRefreshTooltip);

document.addEventListener("keydown", (e) => {
  if (e.metaKey && e.key === "r") {
    e.preventDefault();
    triggerRefresh();
  }
});

async function initSources() {
  try {
    const settings = await NBA.settings();
    if (settings) {
      if (settings.site && !settings.site.includes("streamseaste")) {
        activeSite = settings.site;
      }
      pinnedPath = settings.pinned?.path ?? "";
    }
  } catch {}
  renderSourceOptions(currentSources, activeSite);
}

loadSchedule();
initSources().then(() => triggerRefresh());

// Scores and live states change: keep them fresh while the window is open,
// including in the background. The schedule is cached for 10 minutes in Go,
// and rolls over at midnight.
// The window runs unthrottled in the background (see main.go); this poll and
// the refresh spinner are the only timer and animation in the page.
const POLL_MS = 60_000;
const VISIBLE_MIN_GAP_MS = 15_000;
const MAX_BACKOFF_FACTOR = 16;
let lastPoll = 0;

function poll() {
  lastPoll = Date.now();
  refresh();
  loadSchedule();
}

setInterval(() => {
  // After consecutive failures wait 2, 4, 8, then 16 minutes between tries.
  const factor = Math.min(2 ** refreshFailures, MAX_BACKOFF_FACTOR);
  if (refreshFailures > 0 && Date.now() - lastPoll < factor * POLL_MS - 1000) return;
  poll();
}, POLL_MS);

// Show what changed while the page was hidden or minimized as soon as it is
// visible again, instead of waiting for the next minute, unless a fetch just ran.
window.addEventListener("focus", syncPin);
document.addEventListener("visibilitychange", () => {
  if (!document.hidden) syncPin();
  if (document.hidden || Date.now() - lastPoll < VISIBLE_MIN_GAP_MS) return;
  poll();
});
