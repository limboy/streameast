<div align="center">
  <img src="resources/icon.png" width="96" alt="">
  <h1>NBA Scoreboard &amp; Stream Player</h1>
  <p><strong>Every NBA game in one quiet Mac app: live scores, stats, schedule, menu bar pin, and a built-in HLS/P2P player for your own stream URLs.</strong></p>
</div>

## Features

- **Live scores & standings.** Today's NBA games with scores, conference rank, and record or playoff series status from ESPN.
- **Game details.** Click any game for quarter-by-quarter line scores, team stats, and top performers with automatic live refresh.
- **Schedule.** See the next three days in your local time, with the TV networks carrying each game.
- **Menu bar pin.** Pin any live game to the macOS menu bar while you do something else.
- **Built-in HLS/P2P player.** Attach any authorized `http://` or `https://` HLS (`.m3u8`) or direct media URL to a game—or open one directly from the title bar—with optional WebRTC P2P segment sharing and configurable signaling trackers.

It follows your light or dark theme, and there's no account to create.

## Build from source

Built with Go, TypeScript, and [MyGo](https://github.com/egoist/mygo). You need [Go](https://go.dev/doc/install) 1.27.3+ and [Bun](https://bun.sh/).

```bash
bun install
bun run dev
```

| Command | Purpose |
| --- | --- |
| `bun run dev` | Run the app with live reload |
| `bun run build` | Build the app into `build/` |
| `go test ./...` | Run the Go tests |
| `bun test scripts` | Run the TypeScript tests |

To publish a version, see [Releasing](docs/releasing.md).

## License

MIT
