import { afterEach, expect, test } from "bun:test";
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { parseTag, prepareRelease } from "./prepare-release";

const temporary: string[] = [];
afterEach(() => { for (const path of temporary.splice(0)) rmSync(path, { recursive: true, force: true }); });

function history() {
  const cwd = mkdtempSync(join(tmpdir(), "streameast-release-"));
  temporary.push(cwd);
  const git = (...args: string[]) => execFileSync("git", args, { cwd, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] }).trim();
  git("init", "-b", "main");
  git("config", "user.name", "Release Test");
  git("config", "user.email", "release@example.com");
  const commit = (message: string) => {
    git("-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", message);
    return git("rev-parse", "HEAD");
  };
  const tag = (name: string) => git("-c", "tag.gpgsign=false", "tag", name);
  return { cwd, git, commit, tag };
}

test("accepts semantic release tags and rejects invalid or injectable versions", () => {
  expect(parseTag("v1.20.3-beta.2").version).toBe("1.20.3-beta.2");
  for (const tag of ["v1", "v1.2", "v01.2.3", "v1.2.3-beta.01", "v1.2.3\nAPP_VERSION=bad", "anything"]) {
    expect(() => parseTag(tag)).toThrow("Invalid release tag");
  }
});

test("first release includes history and uses the tag version in its changelog", () => {
  const h = history();
  const hash = h.commit("Add [NBA] schedules");
  h.tag("v0.1.0");
  const release = prepareRelease("v0.1.0", "limboy/streameast", [], h.cwd);
  expect(release.version).toBe("0.1.0");
  expect(release.notes).toContain("Add \\[NBA\\] schedules");
  expect(release.notes).toContain(`/commit/${hash}`);
  expect(release.changelog).toContain("## 0.1.0\n");
  expect(release.latest).toBe(true);
});

test("notes include all changes since the last published stable release, including failed tags", () => {
  const h = history();
  h.commit("Already released");
  h.tag("v1.0.0");
  h.commit("Fix streams");
  h.tag("v1.1.0"); // A tag whose build never published.
  h.commit("Add automatic updates");
  h.tag("v1.2.0");
  const release = prepareRelease("v1.2.0", "limboy/streameast", [
    { tagName: "v1.0.0", isDraft: false, isPrerelease: false },
    { tagName: "v1.1.0", isDraft: true, isPrerelease: false },
  ], h.cwd);
  expect(release.notes).not.toContain("Already released");
  expect(release.notes).toContain("Fix streams");
  expect(release.notes).toContain("Add automatic updates");
  expect(release.notes).toContain("compare/v1.0.0...v1.2.0");
});

test("prereleases and older versions never replace the latest stable feed", () => {
  const h = history();
  h.commit("Release");
  for (const tag of ["v1.0.0", "v2.0.0", "v2.1.0-beta.1"]) h.tag(tag);
  const releases = [{ tagName: "v2.0.0", isDraft: false, isPrerelease: false }];
  expect(prepareRelease("v1.0.0", "limboy/streameast", releases, h.cwd).latest).toBe(false);
  expect(prepareRelease("v2.1.0-beta.1", "limboy/streameast", releases, h.cwd).latest).toBe(false);
  expect(() => prepareRelease("v2.0.0", "limboy/streameast", releases, h.cwd)).toThrow("already published");
});

test("refuses to package a commit different from the release tag", () => {
  const h = history();
  h.commit("Tagged build");
  h.tag("v1.0.0");
  h.commit("Unreleased work");
  expect(() => prepareRelease("v1.0.0", "limboy/streameast", [], h.cwd)).toThrow("checked-out commit");
});
