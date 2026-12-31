import {
  GenericMediaPlayer,
  normalizeStreamURL,
  type PlayerStats,
  type StreamKind,
} from "./p2p-hls";

const $ = <T extends HTMLElement>(selector: string) => document.querySelector<T>(selector)!;

const titleEl = $<HTMLSpanElement>("#player-title");
const statsEl = $<HTMLSpanElement>("#player-stats");
const p2pBtn = $<HTMLButtonElement>("#toggle-p2p");
const editUrlBtn = $<HTMLButtonElement>("#edit-url");
const reloadBtn = $<HTMLButtonElement>("#reload-stream");
const videoEl = $<HTMLVideoElement>("#video");
const overlayEl = $<HTMLDivElement>("#overlay");
const overlayTitleEl = $<HTMLElement>("#overlay-title");
const overlayDetailEl = $<HTMLSpanElement>("#overlay-detail");
const overlayRetryBtn = $<HTMLButtonElement>("#overlay-retry");
const overlayEditBtn = $<HTMLButtonElement>("#overlay-edit");
const urlDialog = $<HTMLDialogElement>("#url-dialog");
const urlForm = $<HTMLFormElement>("#url-form");
const urlInput = $<HTMLInputElement>("#url-input");
const urlCancelBtn = $<HTMLButtonElement>("#url-cancel");

const params = new URLSearchParams(location.search);
let currentURL = params.get("url") ?? "";
const streamTitle = params.get("title") || "Stream Player";
const typeParam = params.get("type");
let currentType: StreamKind | undefined =
  typeParam === "hls" || typeParam === "direct" ? typeParam : undefined;
let p2pEnabled = params.get("p2p") !== "0";
const trackers = params.getAll("tracker").filter(Boolean);

titleEl.textContent = streamTitle;
document.title = streamTitle;

function formatMode(stats: PlayerStats): string {
  const modeLabel =
    stats.mode === "p2p-hls"
      ? "P2P HLS"
      : stats.mode === "native-hls"
      ? "HLS"
      : "Direct";
  if (stats.p2pEnabled && stats.peers > 0) {
    return `${modeLabel} · ${stats.peers} ${stats.peers === 1 ? "peer" : "peers"}`;
  }
  if (stats.p2pEnabled && stats.trackerConnected) {
    return `${modeLabel} · P2P ready`;
  }
  return modeLabel;
}

function renderStats(stats: PlayerStats): void {
  p2pBtn.classList.toggle("on", stats.p2pEnabled);
  p2pBtn.setAttribute("aria-pressed", String(stats.p2pEnabled));
  statsEl.textContent = formatMode(stats);

  if (stats.state === "error") {
    overlayTitleEl.textContent = "Playback failed";
    overlayDetailEl.textContent = stats.error || "Check the stream URL and try again.";
    overlayEl.hidden = false;
  } else {
    overlayEl.hidden = true;
  }
}

const player = new GenericMediaPlayer(videoEl, { onStats: renderStats });

function startStream(url: string): void {
  try {
    currentURL = normalizeStreamURL(url);
    player.load({
      url: currentURL,
      type: currentType,
      p2p: p2pEnabled,
      trackers,
    });
  } catch (err) {
    overlayTitleEl.textContent = "Invalid stream URL";
    overlayDetailEl.textContent = err instanceof Error ? err.message : String(err);
    overlayEl.hidden = false;
  }
}

function openUrlEditor(): void {
  urlInput.value = currentURL;
  if (!urlDialog.open) urlDialog.showModal();
  urlInput.focus();
  urlInput.select();
}

p2pBtn.addEventListener("click", () => {
  p2pEnabled = !p2pEnabled;
  if (currentURL) {
    player.setP2P(p2pEnabled);
  }
});

editUrlBtn.addEventListener("click", openUrlEditor);
overlayEditBtn.addEventListener("click", openUrlEditor);
reloadBtn.addEventListener("click", () => {
  if (currentURL) player.reload();
});
overlayRetryBtn.addEventListener("click", () => {
  if (currentURL) player.reload();
});

urlCancelBtn.addEventListener("click", () => urlDialog.close());
urlDialog.addEventListener("click", (e) => {
  if (e.target === urlDialog) urlDialog.close();
});

urlForm.addEventListener("submit", (e) => {
  e.preventDefault();
  const next = urlInput.value.trim();
  if (!next) return;
  currentType = undefined;
  urlDialog.close();
  startStream(next);
});

function syncFullscreen(): void {
  const h = getComputedStyle(document.documentElement)
    .getPropertyValue("--mygo-titlebar-height")
    .trim();
  document.documentElement.classList.toggle("player-fullscreen", h === "0px");
}

window.addEventListener("resize", syncFullscreen);
new MutationObserver(syncFullscreen).observe(document.documentElement, {
  attributes: true,
  attributeFilter: ["style"],
});
syncFullscreen();

window.addEventListener("beforeunload", () => player.destroy());

if (currentURL) {
  startStream(currentURL);
} else {
  overlayTitleEl.textContent = "No stream URL";
  overlayDetailEl.textContent = "Enter an HLS (.m3u8) or direct media URL to start playback.";
  overlayEl.hidden = false;
}
