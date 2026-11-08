import { execFileSync, spawnSync } from "node:child_process";
import { appendFileSync, mkdirSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";

type Release = { tagName: string; isDraft: boolean; isPrerelease: boolean };

export function parseTag(tag: string) {
  const match = /^v((0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?)$/.exec(tag);
  if (!match || match[5]?.split(".").some((part) => /^0\d+$/.test(part))) {
    throw new Error(`Invalid release tag ${tag}; use vMAJOR.MINOR.PATCH or vMAJOR.MINOR.PATCH-beta.1`);
  }
  return {
    version: match[1]!,
    numbers: [BigInt(match[2]!), BigInt(match[3]!), BigInt(match[4]!)],
    prerelease: Boolean(match[5]),
  };
}

function compare(a: ReturnType<typeof parseTag>, b: ReturnType<typeof parseTag>) {
  for (let i = 0; i < 3; i++) {
    if (a.numbers[i]! < b.numbers[i]!) return -1;
    if (a.numbers[i]! > b.numbers[i]!) return 1;
  }
  return Number(b.prerelease) - Number(a.prerelease);
}

export function prepareRelease(tag: string, repository: string, releases: Release[], cwd = process.cwd()) {
  const current = parseTag(tag);
  if (!/^[\w.-]+\/[\w.-]+$/.test(repository)) throw new Error("Invalid GitHub repository");
  const git = (...args: string[]) => execFileSync("git", args, { cwd, encoding: "utf8" }).trim();
  if (git("rev-parse", `${tag}^{commit}`) !== git("rev-parse", "HEAD")) {
    throw new Error("The release tag must point to the checked-out commit");
  }
  if (releases.some((release) => release.tagName === tag && !release.isDraft)) {
    throw new Error(`${tag} is already published; push a new version instead of replacing an installed update`);
  }

  const stable = releases
    .filter((release) => !release.isDraft && !release.isPrerelease)
    .flatMap((release) => {
      try {
        const parsed = parseTag(release.tagName);
        return parsed.prerelease ? [] : [{ tag: release.tagName, parsed }];
      } catch {
        return [];
      }
    })
    .sort((a, b) => compare(b.parsed, a.parsed));
  // Failed/unpublished tags and tags from other branches must not hide changes.
  const previous = stable.find((release) => compare(release.parsed, current) < 0 &&
    spawnSync("git", ["merge-base", "--is-ancestor", release.tag, "HEAD"], { cwd }).status === 0);
  const commits = git("log", "--reverse", "--no-merges", "--format=%H%x00%s", previous ? `${previous.tag}..HEAD` : "HEAD");
  const escape = (text: string) => text.replace(/[\\`*_[\]<>]/g, "\\$&");
  const changes = commits ? commits.split("\n").map((line) => {
    const [hash, subject] = line.split("\0");
    return `- ${escape(subject!)} ([${hash!.slice(0, 7)}](https://github.com/${repository}/commit/${hash}))`;
  }).join("\n") : "- Maintenance release.";
  const history = previous
    ? `https://github.com/${repository}/compare/${previous.tag}...${tag}`
    : `https://github.com/${repository}/commits/${tag}`;
  const notes = `### What's Changed\n\n${changes}\n\n[Full changelog](${history})\n`;
  return {
    version: current.version,
    latest: !current.prerelease && (!stable[0] || compare(current, stable[0].parsed) > 0),
    notes,
    changelog: `# Changelog\n\n## ${current.version}\n\n${notes}`,
  };
}

if (import.meta.main) {
  const tag = process.env.GITHUB_REF_NAME;
  const repository = process.env.GITHUB_REPOSITORY;
  if (!tag || !repository || process.env.GITHUB_REF_TYPE !== "tag") {
    throw new Error("Run this script from a GitHub Actions tag build");
  }
  const releases = JSON.parse(execFileSync("gh", ["release", "list", "--repo", repository,
    "--limit", "1000", "--json", "tagName,isDraft,isPrerelease"], { encoding: "utf8" })) as Release[];
  const release = prepareRelease(tag, repository, releases);
  mkdirSync(".release", { recursive: true });
  writeFileSync(".release/notes.md", release.notes);
  writeFileSync(".release/CHANGELOG.md", release.changelog);
  if (!process.env.GITHUB_ENV) throw new Error("Missing GITHUB_ENV");
  appendFileSync(process.env.GITHUB_ENV,
    `APP_VERSION=${release.version}\nRELEASE_LATEST=${release.latest}\nRELEASE_CHANGELOG=${resolve(".release/CHANGELOG.md")}\n`);
  console.log(`Prepared ${tag} with release notes${release.latest ? " (latest stable)" : ""}`);
}
