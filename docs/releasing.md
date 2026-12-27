# Releasing

Commit and push the changes you want to ship to `main`, then push a semantic version tag:

```bash
git push origin main
git tag v0.1.0
git push origin v0.1.0
```

The [release workflow](../.github/workflows/release.yml) uses the tag as the app version, tests the project, builds a universal macOS app, signs it with Developer ID, and notarizes it with Apple. It uploads the `.dmg`, signed update archive, update manifest, available delta updates, a command-line installer, and `SHA256SUMS`, then publishes the release automatically. A failed build never publishes an update.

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
