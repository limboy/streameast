import { expect, mock, test } from "bun:test";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";

const preload = readFileSync(new URL("../player.js", import.meta.url), "utf8");

function loadFrame(pathname = "/ClearKeyEmbed.php") {
  const liveSync = { enabled: false };
  const player = Object.assign(new EventTarget(), {
    getConfiguration: () => ({ streaming: { liveSync } }),
    configure: mock(),
  });
  const video = { ui: { getControls: () => ({ getPlayer: () => player }) } };
  const document = Object.assign(new EventTarget(), {
    getElementById: (id: string) => id === "video" ? video : null,
  });
  runInNewContext(preload, {
    window: { top: {} }, location: { pathname }, document,
    MutationObserver: class { observe() {} }, setTimeout() {},
  });
  document.dispatchEvent(new Event("shaka-ui-loaded"));
  return { player, liveSync };
}

test("disables Shaka speed adjustments on each live load, including failover", () => {
  const { player, liveSync } = loadFrame();
  // The embed applies its configuration after UI setup, before each load.
  for (let i = 0; i < 2; i++) {
    liveSync.enabled = true;
    player.dispatchEvent(new Event("loading"));
  }
  expect(player.configure.mock.calls).toEqual([
    ["streaming.liveSync.enabled", false],
    ["streaming.liveSync.enabled", false],
  ]);
});

test("leaves players without live sync and unrelated frames alone", () => {
  const embed = loadFrame();
  embed.player.dispatchEvent(new Event("loading"));
  expect(embed.player.configure).not.toHaveBeenCalled();

  const other = loadFrame("/other");
  other.liveSync.enabled = true;
  other.player.dispatchEvent(new Event("loading"));
  expect(other.player.configure).not.toHaveBeenCalled();
});
