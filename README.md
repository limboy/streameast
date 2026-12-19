# StreamEast NBA

A desktop app for NBA streams, live scores, and schedules. Built with Go, [MyGo](https://github.com/egoist/mygo), and TypeScript.

## Features

- Switch StreamEast mirrors with automatic source speed tests.
- Keep scores and schedules available when a streaming source is unavailable or requires browser verification.
- View today's games grouped into **Live & Upcoming** and **Final**, and open live or finished games for box scores, team stats, and top performers.
- Pin a live game's score to the menu bar; click the score to open its player directly.
- Watch in an integrated player with stream switching, ad blocking, and fullscreen support.
- Check a three-day schedule with local start times and TV networks.
- Native macOS title bar, light and dark themes, and **⌘R** to refresh.
- Automatic macOS update checks with a popup showing what's changed.

## Download

Download the universal `.dmg` from [GitHub Releases](https://github.com/limboy/streameast/releases/latest) and drag **StreamEast NBA** to Applications. Requires macOS 12 or later; supports Apple silicon and Intel Macs.

Installed release builds check for updates shortly after launch and daily while running. The popup shows the release notes and offers to install, remind you later, or skip a version. You can also choose **StreamEast NBA → Check for Updates…**. After installing, restart from the popup or use the update on your next launch. Automatic downloads are optional in the popup. Run the app from a writable Applications folder rather than the mounted disk image to receive updates.

## Getting Started

Requires [Go](https://go.dev/doc/install) 1.27.3+ and [Bun](https://bun.sh/). From the repository directory:

```bash
bun install
bun run dev
```

This launches the desktop app with live reload.

If a source requires browser verification, click **Verify source** and complete the check in the window that opens. The app then reuses that browser session for stream listings and playback. Sources that need verification are labeled in the source menu; scores and schedules remain available from ESPN while streams are blocked.

| Command | Purpose |
| --- | --- |
| `bun run dev:web` | Develop the web interface in a browser |
| `bun run build` | Build the desktop app into `build/` |
| `bun run build:mac` | Build a universal macOS app and disk image |
| `go test ./...` | Run tests |
| `bun run test:release` | Test release notes and update verification |

## Releases

Commit and push the changes you want to ship to `main`, then push a semantic version tag:

```bash
git push origin main
git tag v0.1.0
git push origin v0.1.0
```

The [release workflow](.github/workflows/release.yml) uses the tag as the app version, tests the project, builds a universal macOS app, signs it with Developer ID, and notarizes it with Apple. It uploads the `.dmg`, signed update archive, update manifest, available delta updates, a command-line installer, and `SHA256SUMS`, then publishes the release automatically. A failed build never publishes an update.

Release notes list commits since the previous published stable release reachable from the tag. The same notes appear on GitHub and in the update popup. First releases include the full history. Tags such as `v0.2.0-beta.1` publish prereleases, which stable installations skip. Older version tags never replace the latest stable release. To change an already published version, push a new version tag.

The repository needs these Actions secrets:

| Secret | Value |
| --- | --- |
| `MACOS_CERTIFICATE` | Base64-encoded Developer ID Application `.p12`, including its private key |
| `MACOS_CERTIFICATE_PASSWORD` | Certificate export password; omit for a passwordless `.p12` |
| `APPLE_API_KEY` | Contents of the App Store Connect `AuthKey_*.p8` file |
| `APPLE_API_KEY_ID` | App Store Connect API key ID |
| `APPLE_API_ISSUER_ID` | App Store Connect issuer ID |
| `MYGO_UPDATER_PRIVATE_KEY` | Contents of the app's `mygo-update.key` |

The signing identity is set in the workflow; `mygo.config.ts` embeds only the update public key. Keep a backup of the matching private key outside this repository: existing installations only accept updates signed by that key. Signing credentials stay in a temporary keychain during CI and are removed afterward. Local development never checks for updates; ordinary local builds use ad hoc signing unless `MACOS_SIGNING_IDENTITY` and notarization credentials are supplied.

## License

MIT
