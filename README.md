# StreamEast NBA

A desktop app for NBA streams, live scores, and schedules. Built with Go, [MyGo](https://github.com/egoist/mygo), and TypeScript.

## Features

- Switch StreamEast mirrors with automatic source speed tests.
- View today's games grouped into **Live & Upcoming** and **Final**, with scores, stats, and top performers for finished games.
- Watch in an integrated player with stream switching, ad blocking, and fullscreen support.
- Check a three-day schedule with local start times and TV networks.
- Native macOS title bar, light and dark themes, and **⌘R** to refresh.

## Getting Started

Requires [Go](https://go.dev/doc/install) 1.27.3+ and [Bun](https://bun.sh/). From the repository directory:

```bash
bun install
bun run dev
```

This launches the desktop app with live reload.

| Command | Purpose |
| --- | --- |
| `bun run dev:web` | Develop the web interface in a browser |
| `bun run build` | Build the desktop app into `build/` |
| `go test ./...` | Run tests |

## License

MIT
