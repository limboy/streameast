import { execFileSync } from "node:child_process";
import { createHash, createPublicKey, verify } from "node:crypto";
import { readFileSync, statSync } from "node:fs";
import { basename, join } from "node:path";

type SignedFile = { url: string; size: number; signature: string };
type Manifest = SignedFile & { version: string; notes: string; deltas?: SignedFile[] };

export function verifySignedFile(file: SignedFile, data: Buffer, publicKey: string) {
  const key = createPublicKey({ format: "der", type: "spki", key: Buffer.concat([
    Buffer.from("302a300506032b6570032100", "hex"), Buffer.from(publicKey, "base64"),
  ]) });
  const digest = createHash("sha256").update(data).digest();
  if (data.length !== file.size || !verify(null, digest, key, Buffer.from(file.signature, "base64"))) {
    throw new Error(`Invalid update signature or size: ${file.url}`);
  }
}

export function verifyManifest(manifest: Manifest, version: string, notes: string, baseURL: string) {
  if (manifest.version !== version || manifest.notes?.trim() !== notes.trim()) {
    throw new Error("The update version/release notes do not match the GitHub release");
  }
  if (!manifest.url.startsWith(baseURL) || !manifest.url.endsWith(`-${version}-darwin-universal.tar.gz`)) {
    throw new Error("The update archive URL does not point at this macOS release");
  }
}

if (import.meta.main) {
  const { default: config } = await import("../mygo.config");
  const version = process.env.APP_VERSION;
  if (!version || !process.env.RELEASE_CHANGELOG) throw new Error("Prepare the release before verifying it");
  const directory = "build/darwin-universal";
  const notes = readFileSync(".release/notes.md", "utf8");
  const manifest = JSON.parse(readFileSync(join(directory, "update-darwin-universal.json"), "utf8")) as Manifest;
  const baseURL = `https://github.com/${config.updates.github}/releases/download/v${version}/`;
  verifyManifest(manifest, version, notes, baseURL);
  for (const file of [manifest, ...manifest.deltas ?? []]) {
    if (!file.url.startsWith(baseURL)) throw new Error(`Unexpected asset URL: ${file.url}`);
    verifySignedFile(file, readFileSync(join(directory, basename(new URL(file.url).pathname))), config.updates.publicKey);
  }
  const app = join(directory, "StreamEast NBA.app");
  const plistVersion = execFileSync("plutil", ["-extract", "CFBundleShortVersionString", "raw", "-o", "-",
    join(app, "Contents/Info.plist")], { encoding: "utf8" }).trim();
  if (plistVersion !== version) throw new Error("The app bundle has the wrong version");
  const architectures = execFileSync("lipo", ["-archs", join(app, "Contents/MacOS/StreamEast NBA")], { encoding: "utf8" });
  if (!architectures.includes("arm64") || !architectures.includes("x86_64")) throw new Error("The app is not universal");
  if (!statSync(join(directory, `streameast-nba-${version}.dmg`)).size) throw new Error("The disk image is empty");
  // MyGo lists assets by basename because GitHub stores them in one directory.
  for (const line of readFileSync("build/SHA256SUMS", "utf8").trim().split("\n")) {
    const [expected, name] = line.split(/\s+/);
    const data = readFileSync(join(directory, name!));
    if (createHash("sha256").update(data).digest("hex") !== expected) throw new Error(`Checksum mismatch: ${name}`);
  }
  console.log(`Verified macOS ${version}: universal app, installer, signed updates, checksums, and release notes`);
}
