export type StreamKind = "hls" | "direct";
export type PlaybackMode = "native-hls" | "p2p-hls" | "direct";
export type PlaybackState = "idle" | "loading" | "playing" | "buffering" | "error";

export interface HLSVariant {
  url: string;
  bandwidth?: number;
  resolution?: string;
}

export interface HLSSegment {
  url: string;
  duration: number;
}

export interface HLSPlaylist {
  kind: "master" | "media";
  variants: HLSVariant[];
  segments: HLSSegment[];
  targetDuration?: number;
}

export interface PlayerLoadOptions {
  url: string;
  type?: StreamKind;
  p2p: boolean;
  trackers: string[];
}

export interface PlayerStats {
  mode: PlaybackMode;
  state: PlaybackState;
  p2pEnabled: boolean;
  peers: number;
  trackerConnected: boolean;
  httpBytes: number;
  p2pBytes: number;
  error?: string;
}

export interface SegmentFetchResult {
  data: ArrayBuffer;
  source: "http" | "p2p" | "cache";
}

export interface P2PTransport {
  readonly peerCount: number;
  readonly trackerConnected: boolean;
  connect(streamId: string): void;
  fetchSegment(url: string, signal?: AbortSignal): Promise<SegmentFetchResult>;
  destroy(): void;
}

export interface MSEAdapter {
  isSupported(): boolean;
  attach(
    video: HTMLVideoElement,
    url: string,
    transport: P2PTransport,
    onError: (message: string) => void,
  ): () => void;
}

/** Classifies a stream URL as HLS (.m3u8/.m3u) or direct media. */
export function detectStreamKind(rawURL: string, hint?: StreamKind): StreamKind {
  if (hint === "hls" || hint === "direct") return hint;
  try {
    const u = new URL(rawURL);
    const path = u.pathname.toLowerCase();
    if (path.endsWith(".m3u8") || path.endsWith(".m3u") || u.search.toLowerCase().includes(".m3u8")) {
      return "hls";
    }
  } catch {
    // fall through
  }
  return "direct";
}

/** Validates an http:// or https:// stream URL. */
export function normalizeStreamURL(rawURL: string): string {
  const trimmed = rawURL.trim();
  const u = new URL(trimmed);
  if ((u.protocol !== "http:" && u.protocol !== "https:") || !u.hostname) {
    throw new Error("Stream URL must start with http:// or https://");
  }
  return u.toString();
}

/** Deterministic FNV-1a hex topic hash for P2P swarm discovery. */
export function swarmIdForURL(rawURL: string): string {
  let hash = 0x811c9dc5;
  for (let i = 0; i < rawURL.length; i++) {
    hash ^= rawURL.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return "stream-" + (hash >>> 0).toString(16).padStart(8, "0");
}

/** Parses an HLS master or media playlist and resolves relative URLs. */
export function parseHLSPlaylist(content: string, baseURL: string): HLSPlaylist {
  const lines = content
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean);
  const variants: HLSVariant[] = [];
  const segments: HLSSegment[] = [];
  let targetDuration: number | undefined;

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]!;
    if (line.startsWith("#EXT-X-TARGETDURATION:")) {
      const value = Number(line.slice("#EXT-X-TARGETDURATION:".length));
      if (Number.isFinite(value)) targetDuration = value;
      continue;
    }
    if (line.startsWith("#EXT-X-STREAM-INF:")) {
      const attrs = line.slice("#EXT-X-STREAM-INF:".length);
      const next = lines[i + 1];
      if (next && !next.startsWith("#")) {
        const bwMatch = attrs.match(/BANDWIDTH=(\d+)/i);
        const resMatch = attrs.match(/RESOLUTION=(\d+x\d+)/i);
        variants.push({
          url: new URL(next, baseURL).toString(),
          bandwidth: bwMatch ? Number(bwMatch[1]) : undefined,
          resolution: resMatch ? resMatch[1] : undefined,
        });
        i++;
      }
      continue;
    }
    if (line.startsWith("#EXTINF:")) {
      const durText = line.slice("#EXTINF:".length).split(",")[0] ?? "";
      const duration = Number(durText);
      const next = lines[i + 1];
      if (next && !next.startsWith("#")) {
        segments.push({
          url: new URL(next, baseURL).toString(),
          duration: Number.isFinite(duration) ? duration : 0,
        });
        i++;
      }
    }
  }

  return {
    kind: variants.length > 0 ? "master" : "media",
    variants,
    segments,
    targetDuration,
  };
}

/** Bounded LRU cache for media segments shared across HTTP and P2P transfers. */
export class SegmentCache {
  private readonly entries = new Map<string, ArrayBuffer>();
  private totalBytes = 0;

  constructor(private readonly maxBytes = 32 * 1024 * 1024) {}

  get size(): number {
    return this.entries.size;
  }

  get bytes(): number {
    return this.totalBytes;
  }

  get(key: string): ArrayBuffer | undefined {
    const value = this.entries.get(key);
    if (!value) return undefined;
    // Refresh recency for LRU ordering.
    this.entries.delete(key);
    this.entries.set(key, value);
    return value;
  }

  set(key: string, value: ArrayBuffer): void {
    if (value.byteLength > this.maxBytes) return;
    const prev = this.entries.get(key);
    if (prev) {
      this.totalBytes -= prev.byteLength;
      this.entries.delete(key);
    }
    this.entries.set(key, value);
    this.totalBytes += value.byteLength;
    while (this.totalBytes > this.maxBytes && this.entries.size > 0) {
      const oldestKey = this.entries.keys().next().value;
      if (oldestKey === undefined) break;
      const oldest = this.entries.get(oldestKey);
      this.entries.delete(oldestKey);
      if (oldest) this.totalBytes -= oldest.byteLength;
    }
  }

  clear(): void {
    this.entries.clear();
    this.totalBytes = 0;
  }
}

export interface WebRTCP2PTransportOptions {
  trackers: string[];
  peerTimeoutMs?: number;
  maxCacheBytes?: number;
  fetchImpl?: typeof fetch;
  onStats?: () => void;
}

/**
 * Generic WebRTC DataChannel + WebSocket signaling segment transport.
 * Falls back cleanly to standard HTTP fetch whenever no trackers or peers respond.
 */
export class WebRTCP2PTransport implements P2PTransport {
  private readonly cache: SegmentCache;
  private readonly trackers: string[];
  private readonly peerTimeoutMs: number;
  private readonly fetchImpl: typeof fetch;
  private readonly onStats?: () => void;
  private readonly sockets: WebSocket[] = [];
  private readonly peerChannels = new Map<string, RTCDataChannel>();
  private readonly pendingPeerRequests = new Map<string, (data: ArrayBuffer | null) => void>();
  private connectedTrackers = 0;
  private destroyed = false;

  constructor(options: WebRTCP2PTransportOptions) {
    this.trackers = options.trackers;
    this.peerTimeoutMs = options.peerTimeoutMs ?? 1500;
    this.cache = new SegmentCache(options.maxCacheBytes);
    this.fetchImpl = options.fetchImpl ?? fetch.bind(globalThis);
    this.onStats = options.onStats;
  }

  get peerCount(): number {
    let open = 0;
    for (const ch of this.peerChannels.values()) {
      if (ch.readyState === "open") open++;
    }
    return open;
  }

  get trackerConnected(): boolean {
    return this.connectedTrackers > 0;
  }

  connect(streamId: string): void {
    if (this.destroyed || this.trackers.length === 0 || typeof WebSocket === "undefined") {
      return;
    }
    for (const trackerURL of this.trackers) {
      try {
        const ws = new WebSocket(trackerURL);
        ws.addEventListener("open", () => {
          if (this.destroyed) {
            ws.close();
            return;
          }
          this.connectedTrackers++;
          ws.send(JSON.stringify({ type: "announce", swarm: streamId }));
          this.onStats?.();
        });
        ws.addEventListener("close", () => {
          this.connectedTrackers = Math.max(0, this.connectedTrackers - 1);
          this.onStats?.();
        });
        ws.addEventListener("error", () => {
          this.onStats?.();
        });
        this.sockets.push(ws);
      } catch {
        // Invalid or unreachable tracker: HTTP fallback remains active.
      }
    }
  }

  /** Registers an externally established peer data channel (useful for tests or custom signaling). */
  registerPeerChannel(peerId: string, channel: RTCDataChannel): void {
    if (this.destroyed) return;
    this.peerChannels.set(peerId, channel);
    channel.addEventListener("message", (event) => {
      this.handlePeerMessage(channel, event.data);
    });
    channel.addEventListener("close", () => {
      this.peerChannels.delete(peerId);
      this.onStats?.();
    });
    this.onStats?.();
  }

  private handlePeerMessage(channel: RTCDataChannel, raw: unknown): void {
    if (typeof raw !== "string") return;
    try {
      const msg = JSON.parse(raw) as { type?: string; id?: string; payload?: string };
      if (msg.type === "want" && msg.id) {
        const cached = this.cache.get(msg.id);
        if (cached && channel.readyState === "open") {
          const bytes = new Uint8Array(cached);
          let bin = "";
          for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]!);
          channel.send(JSON.stringify({ type: "seg", id: msg.id, payload: btoa(bin) }));
        }
      } else if (msg.type === "seg" && msg.id && msg.payload) {
        const resolve = this.pendingPeerRequests.get(msg.id);
        if (!resolve) return;
        this.pendingPeerRequests.delete(msg.id);
        const bin = atob(msg.payload);
        const buf = new Uint8Array(bin.length);
        for (let i = 0; i < bin.length; i++) buf[i] = bin.charCodeAt(i);
        resolve(buf.buffer);
      }
    } catch {
      // Ignore malformed peer messages.
    }
  }

  private requestFromPeers(url: string): Promise<ArrayBuffer | null> {
    const openChannels = [...this.peerChannels.values()].filter((ch) => ch.readyState === "open");
    if (openChannels.length === 0) return Promise.resolve(null);

    return new Promise((resolve) => {
      const timer = setTimeout(() => {
        this.pendingPeerRequests.delete(url);
        resolve(null);
      }, this.peerTimeoutMs);

      this.pendingPeerRequests.set(url, (data) => {
        clearTimeout(timer);
        resolve(data);
      });

      const payload = JSON.stringify({ type: "want", id: url });
      for (const ch of openChannels) {
        try {
          ch.send(payload);
        } catch {
          // Ignore send failure on closing channel.
        }
      }
    });
  }

  async fetchSegment(url: string, signal?: AbortSignal): Promise<SegmentFetchResult> {
    const cached = this.cache.get(url);
    if (cached) {
      return { data: cached, source: "cache" };
    }

    const fromPeer = await this.requestFromPeers(url);
    if (fromPeer) {
      this.cache.set(url, fromPeer);
      return { data: fromPeer, source: "p2p" };
    }

    const resp = await this.fetchImpl(url, { signal });
    if (!resp.ok) {
      throw new Error(`HTTP ${resp.status} loading segment`);
    }
    const data = await resp.arrayBuffer();
    this.cache.set(url, data);
    return { data, source: "http" };
  }

  destroy(): void {
    this.destroyed = true;
    for (const resolve of this.pendingPeerRequests.values()) resolve(null);
    this.pendingPeerRequests.clear();
    for (const ch of this.peerChannels.values()) {
      try {
        ch.close();
      } catch {}
    }
    this.peerChannels.clear();
    for (const ws of this.sockets) {
      try {
        ws.close();
      } catch {}
    }
    this.sockets.length = 0;
    this.connectedTrackers = 0;
    this.cache.clear();
  }
}

export interface GenericMediaPlayerCallbacks {
  onStats?: (stats: PlayerStats) => void;
  mseAdapter?: MSEAdapter;
}

/**
 * Generic HLS / P2P / direct media controller wrapping an HTMLVideoElement.
 * Uses MSE + P2P transport when an MSE adapter is provided and supported,
 * otherwise uses native HLS playback (supported natively in macOS WKWebView).
 */
export class GenericMediaPlayer {
  private transport: P2PTransport | null = null;
  private detachMSE: (() => void) | null = null;
  private currentOptions: PlayerLoadOptions | null = null;
  private stats: PlayerStats = {
    mode: "direct",
    state: "idle",
    p2pEnabled: false,
    peers: 0,
    trackerConnected: false,
    httpBytes: 0,
    p2pBytes: 0,
  };

  private readonly onWaiting = () => this.updateStats({ state: "buffering" });
  private readonly onPlaying = () => this.updateStats({ state: "playing", error: undefined });
  private readonly onLoadedMeta = () => {
    if (this.stats.state === "loading") {
      this.updateStats({ state: "playing", error: undefined });
    }
  };
  private readonly onError = () => {
    const code = this.video.error?.code;
    const message =
      code === 2
        ? "Network error while loading stream"
        : code === 3
        ? "Media decode error"
        : code === 4
        ? "Unsupported or unavailable stream format"
        : "Unable to play stream";
    this.updateStats({ state: "error", error: message });
  };

  constructor(
    private readonly video: HTMLVideoElement,
    private readonly callbacks: GenericMediaPlayerCallbacks = {},
  ) {
    this.video.addEventListener("waiting", this.onWaiting);
    this.video.addEventListener("playing", this.onPlaying);
    this.video.addEventListener("loadedmetadata", this.onLoadedMeta);
    this.video.addEventListener("error", this.onError);
  }

  getStats(): PlayerStats {
    return { ...this.stats };
  }

  load(options: PlayerLoadOptions): void {
    this.teardownPlayback();
    const url = normalizeStreamURL(options.url);
    const kind = detectStreamKind(url, options.type);
    this.currentOptions = { ...options, url, type: kind };

    const wantsP2P = options.p2p && kind === "hls";
    const mse = this.callbacks.mseAdapter;
    const useMSE = kind === "hls" && Boolean(mse && mse.isSupported());

    const transport = new WebRTCP2PTransport({
      trackers: wantsP2P ? options.trackers : [],
      onStats: () => this.syncTransportStats(),
    });
    this.transport = transport;

    const mode: PlaybackMode =
      kind === "direct" ? "direct" : useMSE && wantsP2P ? "p2p-hls" : "native-hls";

    this.updateStats({
      mode,
      state: "loading",
      p2pEnabled: wantsP2P,
      peers: 0,
      trackerConnected: false,
      httpBytes: 0,
      p2pBytes: 0,
      error: undefined,
    });

    if (wantsP2P && options.trackers.length > 0) {
      transport.connect(swarmIdForURL(url));
    }

    if (useMSE && mse) {
      this.detachMSE = mse.attach(this.video, url, transport, (message) => {
        this.updateStats({ state: "error", error: message });
      });
      return;
    }

    if (kind === "hls" && this.video.canPlayType("application/vnd.apple.mpegurl") === "") {
      this.updateStats({
        state: "error",
        error: "This WebView does not support native HLS and no MSE adapter is loaded",
      });
      return;
    }

    this.video.src = url;
    this.video.load();
    void this.video.play().catch(() => {
      // Autoplay may require user interaction; controls remain visible.
    });
  }

  reload(): void {
    if (!this.currentOptions) return;
    this.load(this.currentOptions);
  }

  setP2P(enabled: boolean): void {
    if (!this.currentOptions) return;
    this.load({ ...this.currentOptions, p2p: enabled });
  }

  private syncTransportStats(): void {
    if (!this.transport) return;
    this.updateStats({
      peers: this.transport.peerCount,
      trackerConnected: this.transport.trackerConnected,
    });
  }

  private updateStats(patch: Partial<PlayerStats>): void {
    this.stats = { ...this.stats, ...patch };
    this.callbacks.onStats?.(this.getStats());
  }

  private teardownPlayback(): void {
    if (this.detachMSE) {
      this.detachMSE();
      this.detachMSE = null;
    }
    if (this.transport) {
      this.transport.destroy();
      this.transport = null;
    }
    this.video.pause();
    this.video.removeAttribute("src");
    this.video.load();
  }

  destroy(): void {
    this.teardownPlayback();
    this.video.removeEventListener("waiting", this.onWaiting);
    this.video.removeEventListener("playing", this.onPlaying);
    this.video.removeEventListener("loadedmetadata", this.onLoadedMeta);
    this.video.removeEventListener("error", this.onError);
  }
}
