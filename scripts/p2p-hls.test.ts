import { expect, test } from "bun:test";
import {
  SegmentCache,
  WebRTCP2PTransport,
  detectStreamKind,
  normalizeStreamURL,
  parseHLSPlaylist,
  swarmIdForURL,
} from "../src/p2p-hls";

test("detectStreamKind identifies HLS playlists and direct media", () => {
  expect(detectStreamKind("https://cdn.example.com/live/master.m3u8")).toBe("hls");
  expect(detectStreamKind("https://cdn.example.com/play?src=feed.m3u8")).toBe("hls");
  expect(detectStreamKind("https://cdn.example.com/video/game.mp4")).toBe("direct");
  expect(detectStreamKind("https://cdn.example.com/live", "hls")).toBe("hls");
});

test("normalizeStreamURL allows only http/https URLs", () => {
  expect(normalizeStreamURL(" https://cdn.example.com/live.m3u8 ")).toBe("https://cdn.example.com/live.m3u8");
  expect(() => normalizeStreamURL("javascript:alert(1)")).toThrow();
  expect(() => normalizeStreamURL("file:///tmp/video.mp4")).toThrow();
});

test("swarmIdForURL produces stable topic IDs", () => {
  const a = swarmIdForURL("https://cdn.example.com/live/master.m3u8");
  const b = swarmIdForURL("https://cdn.example.com/live/master.m3u8");
  const c = swarmIdForURL("https://cdn.example.com/live/other.m3u8");
  expect(a).toBe(b);
  expect(a).not.toBe(c);
  expect(a.startsWith("stream-")).toBe(true);
});

test("parseHLSPlaylist parses master and media playlists", () => {
  const master = parseHLSPlaylist(
    [
      "#EXTM3U",
      "#EXT-X-STREAM-INF:BANDWIDTH=2800000,RESOLUTION=1280x720",
      "720p/index.m3u8",
      "#EXT-X-STREAM-INF:BANDWIDTH=5000000,RESOLUTION=1920x1080",
      "1080p/index.m3u8",
    ].join("\n"),
    "https://cdn.example.com/live/master.m3u8",
  );
  expect(master.kind).toBe("master");
  expect(master.variants).toEqual([
    { url: "https://cdn.example.com/live/720p/index.m3u8", bandwidth: 2800000, resolution: "1280x720" },
    { url: "https://cdn.example.com/live/1080p/index.m3u8", bandwidth: 5000000, resolution: "1920x1080" },
  ]);

  const media = parseHLSPlaylist(
    [
      "#EXTM3U",
      "#EXT-X-TARGETDURATION:6",
      "#EXTINF:6.0,",
      "seg001.ts",
      "#EXTINF:5.5,",
      "seg002.ts",
    ].join("\n"),
    "https://cdn.example.com/live/720p/index.m3u8",
  );
  expect(media.kind).toBe("media");
  expect(media.targetDuration).toBe(6);
  expect(media.segments).toEqual([
    { url: "https://cdn.example.com/live/720p/seg001.ts", duration: 6 },
    { url: "https://cdn.example.com/live/720p/seg002.ts", duration: 5.5 },
  ]);
});

test("SegmentCache evicts least recently used entries over maxBytes", () => {
  const cache = new SegmentCache(10);
  cache.set("a", new Uint8Array([1, 2, 3, 4]).buffer);
  cache.set("b", new Uint8Array([5, 6, 7, 8]).buffer);
  // Touch "a" so "b" becomes least recently used.
  expect(cache.get("a")?.byteLength).toBe(4);
  cache.set("c", new Uint8Array([9, 10, 11, 12]).buffer);
  expect(cache.get("b")).toBeUndefined();
  expect(cache.get("a")?.byteLength).toBe(4);
  expect(cache.get("c")?.byteLength).toBe(4);
  expect(cache.bytes).toBe(8);
});

test("WebRTCP2PTransport falls back to HTTP and caches segments", async () => {
  let fetches = 0;
  const transport = new WebRTCP2PTransport({
    trackers: [],
    fetchImpl: (async () => {
      fetches++;
      return new Response(new Uint8Array([10, 20, 30]));
    }) as unknown as typeof fetch,
  });

  const first = await transport.fetchSegment("https://cdn.example.com/seg1.ts");
  expect(first.source).toBe("http");
  expect(new Uint8Array(first.data)).toEqual(new Uint8Array([10, 20, 30]));

  const second = await transport.fetchSegment("https://cdn.example.com/seg1.ts");
  expect(second.source).toBe("cache");
  expect(fetches).toBe(1);
  transport.destroy();
});

test("WebRTCP2PTransport fetches segments from connected peer channels", async () => {
  const sent: string[] = [];
  const listeners = new Map<string, Array<(e: { data?: string }) => void>>();
  const fakeChannel = {
    readyState: "open",
    addEventListener(type: string, fn: (e: { data?: string }) => void) {
      const list = listeners.get(type) ?? [];
      list.push(fn);
      listeners.set(type, list);
    },
    send(msg: string) {
      sent.push(msg);
      const parsed = JSON.parse(msg) as { type: string; id: string };
      if (parsed.type === "want") {
        const reply = JSON.stringify({ type: "seg", id: parsed.id, payload: btoa("hello") });
        for (const fn of listeners.get("message") ?? []) fn({ data: reply });
      }
    },
    close() {},
  } as unknown as RTCDataChannel;

  const transport = new WebRTCP2PTransport({
    trackers: [],
    fetchImpl: (async () => {
      throw new Error("HTTP fallback should not run when peer replies");
    }) as unknown as typeof fetch,
  });
  transport.registerPeerChannel("peer-1", fakeChannel);
  expect(transport.peerCount).toBe(1);

  const res = await transport.fetchSegment("https://cdn.example.com/seg2.ts");
  expect(res.source).toBe("p2p");
  expect(new TextDecoder().decode(res.data)).toBe("hello");
  expect(sent.length).toBe(1);
  transport.destroy();
});
