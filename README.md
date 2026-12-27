<div align="center">
  <img src="resources/icon.png" width="96" alt="">
  <h1>StreamEast NBA</h1>
  <p><strong>Every NBA game in one quiet Mac app: scores, stats, schedule, and streams.</strong></p>
  <p><a href="https://github.com/limboy/streameast/releases/latest">Download for macOS</a></p>
</div>

![Today's games with scores, conference rank, and record for each team](docs/images/games.png)

## Why use it

Following the NBA on StreamEast in a browser means finding a mirror that works, closing popups, and clicking through invisible ads before the video plays. This app does that part for you:

- **Click a game, watch it.** Live games open in their own player window, with popups and ad redirects blocked. If a stream is bad, switch servers from the title bar.
- **Find a working mirror quickly.** The app tests the known mirrors and shows how fast each one responds.
- **Keep the score in view.** Pin a live game to the menu bar while you do something else, then click the score to open the player.
- **Get scores even when streams are down.** Scores, stats, and schedules come from ESPN, so they don't depend on a mirror working.

It follows your light or dark theme, and there's no account to create.

## A closer look

**Game details.** Open a live or finished game for the score by quarter, team stats, and top performers.

![Score by quarter and team stats for a finished game](docs/images/game-details.png)

**Schedule.** See the next three days in your local time, with the TV networks carrying each game.

![Upcoming games with local start times and TV networks](docs/images/schedule.png)

## Install

1. Download the `.dmg` from the [latest release](https://github.com/limboy/streameast/releases/latest).
2. Drag **StreamEast NBA** to Applications and open it.

Requires macOS 12 or later, on Apple silicon or Intel. The app checks for updates and asks before installing one.

If a mirror asks for browser verification, click **Verify source** and complete the check in the window that opens.

## About the streams

This project hosts no video. It opens streams from third-party StreamEast sites, which it isn't affiliated with and doesn't control. Those streams may be unlicensed, and watching them may not be legal where you live. They can also break or disappear at any time. For an official option, check the networks listed in the schedule or NBA League Pass.

This project isn't affiliated with the NBA or ESPN.

## Build from source

Built with Go, TypeScript, and [MyGo](https://github.com/egoist/mygo). You need [Go](https://go.dev/doc/install) 1.27.3+ and [Bun](https://bun.sh/).

```bash
git clone https://github.com/limboy/streameast.git
cd streameast
bun install
bun run dev
```

| Command | Purpose |
| --- | --- |
| `bun run dev` | Run the app with live reload |
| `bun run build` | Build the app into `build/` |
| `go test ./...` | Run the tests |

To publish a version, see [Releasing](docs/releasing.md).

## License

MIT
