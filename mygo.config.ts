import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "StreamEast NBA",
  identifier: "com.example.streameastnba",
  // Release builds take their version directly from the pushed v* tag.
  version: process.env.APP_VERSION || "0.1.0",
  // `mygo dev` runs devCommand and loads devUrl; `mygo build` runs
  // buildCommand and embeds frontendDist into the app.
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
  updates: {
    github: "limboy/streameast",
    publicKey: "Jcwx8Z0tvaM+vmVJlq8t0LTVl21oVd38Hllh8SDGxIM=",
    changelog: process.env.RELEASE_CHANGELOG,
  },
  macos: {
    minimumSystemVersion: "12.0",
    signingIdentity: process.env.MACOS_SIGNING_IDENTITY,
    notarize: process.env.NOTARY_KEYCHAIN
      ? { keychainProfile: "streameast-notary", keychain: process.env.NOTARY_KEYCHAIN }
      : undefined,
  },
});
