---
name: release
description: Use when publishing a Multica release from this fork — cutting a vX.Y.Z tag, building the CLI archives and the macOS/Windows desktop installers on this machine, uploading them to the GitHub release, and moving Latest. Covers preflight checks, Apple signing and notarization, asset verification, and rerun recovery. Not for container images, which ship separately through deploy/images/build-and-push.sh.
---

# Releasing Multica

This fork publishes releases from a maintainer's machine. No CI job builds or
uploads release artifacts, so every step below runs here, and installed clients
keep updating from the previous release until you mark the new one Latest.

## What a release contains

| Artifact | Built by | Update metadata |
| --- | --- | --- |
| CLI archives for darwin/linux/windows × amd64/arm64, plus `checksums.txt` | GoReleaser, from the repo root | `multica update` and the install scripts read the release assets |
| macOS desktop, arm64 and x64 (dmg + zip) | `apps/desktop/scripts/package.mjs` | `latest-mac.yml`, `latest-x64-mac.yml` |
| Windows desktop, x64 and arm64 (nsis) | the same script | `latest.yml`, `latest-arm64.yml` |

There is no Linux desktop build, so installed Linux desktop clients never see an
update. Linux CLIs still self-update from the CLI archives.

## Before starting

Confirm all of these, and stop if any is missing:

- Working tree is clean and HEAD is the commit to release (`git status --porcelain` prints nothing).
- `gh auth status` is signed in to `zero2torque/multica` with a token that can write releases (`gh auth token`).
- GoReleaser v2 is installed (`goreleaser --version`).
- A Developer ID Application identity is in the login keychain (`security find-identity -v -p codesigning`).
- `APPLE_ID`, `APPLE_APP_SPECIFIC_PASSWORD`, and `APPLE_TEAM_ID` are exported. Without `APPLE_TEAM_ID` the packaging script skips notarization, and the `afterSign` gate then fails the publish.
- Node 22 and pnpm are installed and `pnpm install --frozen-lockfile` has run.
- Windows packaging from macOS needs electron-builder to run the NSIS uninstaller step on Windows: it tries its native reader first, then a Parallels Windows VM. If neither works here, run the Windows step from a Windows host with the same command.

## Steps

1. **Sync and preflight.**
   ```bash
   git fetch origin --tags
   git status --porcelain          # must be empty
   git log --oneline -1
   ```

2. **Pick the version.** Read the newest tag with `git describe --tags --abbrev=0`, propose the next patch, and confirm patch/minor/major or an explicit version with the user. Tags must look like `vX.Y.Z`; a prerelease adds a suffix (`vX.Y.Z-rc.1`).

3. **Run the checks.** Fail closed on any of them.
   ```bash
   (cd server && go build ./... && go vet ./...)
   (cd server && govulncheck ./...)   # go install golang.org/x/vuln/cmd/govulncheck@latest
   pnpm --filter @multica/desktop typecheck
   pnpm --filter @multica/desktop test
   ```
   Run `make test` as well when the managed environment is up (`make up`).

4. **Tag and push.** GoReleaser needs the tag on HEAD and a clean tree.
   ```bash
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```

5. **Publish the CLI.** From the repo root; this creates the GitHub release and uploads the archives and `checksums.txt`. It does not move Latest.
   ```bash
   GITHUB_TOKEN=$(gh auth token) goreleaser release --clean
   ```

6. **Package and publish the desktop installers.**
   ```bash
   cd apps/desktop
   export MULTICA_RELEASE_TAG=vX.Y.Z
   export GH_TOKEN=$(gh auth token)
   export APPLE_ID=… APPLE_APP_SPECIFIC_PASSWORD=… APPLE_TEAM_ID=…
   # Unsigned Windows installer unless CSC_LINK/CSC_KEY_PASSWORD are set.
   export CSC_IDENTITY_AUTO_DISCOVERY=false
   node scripts/package.mjs --mac --win --x64 --arm64 --publish always
   ```
   `MULTICA_RELEASE_TAG` is what makes electron-builder publish to this tag's release instead of the pinned version's. On a same-tag rerun, also export `EP_GH_IGNORE_TIME=true` so assets are replaced after electron-builder's two-hour safety window.

7. **Verify the assets before touching Latest.**
   ```bash
   gh release view vX.Y.Z --json assets --jq '.assets[].name' | sort
   ```
   Expect `checksums.txt`, six `multica-cli-<version>-<os>-<arch>` archives, six legacy `multica_<os>_<arch>` archives, `multica-desktop-<version>-mac-{arm64,x64}.{dmg,zip}` with `latest-mac.yml` and `latest-x64-mac.yml`, and `multica-desktop-<version>-windows-{x64,arm64}.exe` with `latest.yml` and `latest-arm64.yml`. A missing update-metadata file means that platform's clients will not update; rerun step 6 for it.

8. **Mark Latest.** Stable tags only — a prerelease tag never becomes the update feed.
   ```bash
   gh release edit vX.Y.Z --latest
   gh api repos/zero2torque/multica/releases/latest --jq .tag_name
   ```
   The second command must print the tag you just published.

9. **Report.** Give the user the release URL, the asset list, and whether Latest moved.

## Reruns and failures

Every step is rerunnable against the same tag: GoReleaser replaces the CLI assets it owns, and electron-builder replaces the desktop assets. A half-published release stays out of the update feed as long as you do not mark it Latest.

To abandon a broken release, publish a higher patch version instead of moving Latest backwards — installed clients may otherwise install an older binary.

## Never

- Move Latest before step 7 passes, or by hand with `gh release edit --latest` outside step 8.
- Publish a prerelease tag as Latest.
- Publish a macOS build that skipped notarization.
- Delete and recreate a tag that clients may already have polled.
