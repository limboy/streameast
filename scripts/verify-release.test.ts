import { expect, test } from "bun:test";
import { createHash, generateKeyPairSync, sign } from "node:crypto";
import { verifyManifest, verifySignedFile } from "./verify-release";

test("accepts an Ed25519 update and rejects modified archives or the wrong key", () => {
  const keys = generateKeyPairSync("ed25519");
  const publicKey = keys.publicKey.export({ format: "der", type: "spki" }).subarray(-32).toString("base64");
  const data = Buffer.from("signed macOS update archive");
  const file = {
    url: "https://github.com/limboy/streameast/releases/download/v1.0.0/app.tar.gz",
    size: data.length,
    signature: sign(null, createHash("sha256").update(data).digest(), keys.privateKey).toString("base64"),
  };
  verifySignedFile(file, data, publicKey);
  expect(() => verifySignedFile(file, Buffer.from("unsigned macOS update file"), publicKey)).toThrow("Invalid update signature");
  const otherKey = generateKeyPairSync("ed25519").publicKey.export({ format: "der", type: "spki" }).subarray(-32).toString("base64");
  expect(() => verifySignedFile(file, data, otherKey)).toThrow("Invalid update signature");
});

test("rejects mismatched versions, missing popup notes, and update URLs for another release", () => {
  const baseURL = "https://github.com/limboy/streameast/releases/download/v1.0.0/";
  const manifest = { version: "1.0.0", notes: "Fix playback", url: `${baseURL}streameast-nba-1.0.0-darwin-universal.tar.gz`, size: 10, signature: "test" };
  verifyManifest(manifest, "1.0.0", "Fix playback\n", baseURL);
  expect(() => verifyManifest(manifest, "1.1.0", "Fix playback", baseURL)).toThrow("version/release notes");
  expect(() => verifyManifest({ ...manifest, notes: "" }, "1.0.0", "Fix playback", baseURL)).toThrow("version/release notes");
  expect(() => verifyManifest({ ...manifest, url: manifest.url.replace("v1.0.0/", "v0.9.0/") }, "1.0.0", "Fix playback", baseURL)).toThrow("archive URL");
});
