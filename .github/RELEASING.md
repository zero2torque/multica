# Release runbook

Releases are published from a maintainer's machine. No CI job builds or uploads
release artifacts: a tag push only records the commit. The executable runbook is
[`skills/release/SKILL.md`](../../skills/release/SKILL.md) — run it with an agent
or follow it by hand.

## What ships

- **CLI** — GoReleaser builds darwin/linux/windows × amd64/arm64 archives plus
  `checksums.txt`. `multica update`, the install scripts, and the desktop CLI
  bootstrap all read those assets.
- **Desktop** — `apps/desktop/scripts/package.mjs` builds signed and notarized
  macOS installers (arm64, x64) and Windows installers (x64, arm64), and
  publishes them to the same release.
- **No Linux desktop build**, so installed Linux desktop clients never update.
  Linux CLIs still self-update from the CLI archives.
- **Container images** are published separately with
  `deploy/images/build-and-push.sh`; they are not part of a release.

## Invariants

- **Latest moves last.** GoReleaser publishes with `make_latest: false`, and
  `multica update` plus electron-updater both read Latest. Mark the release
  Latest only after every artifact and its update metadata (`latest-mac.yml`,
  `latest-x64-mac.yml`, `latest.yml`, `latest-arm64.yml`) is on the release.
- **A prerelease tag never becomes Latest.** Only a stable `vX.Y.Z` tag does.
- **Never move Latest backwards** to fix a bad release; publish a higher patch
  instead, because installed clients may install an older binary.
- **A macOS build must be notarized.** `apps/desktop/scripts/verify-mac-release.mjs`
  runs `spctl` and `stapler validate` before publication, so an unnotarized
  build fails instead of shipping.

## Checks before publishing

`go build`, `go vet`, `govulncheck ./...` in `server/`, plus the desktop
typecheck and tests, run on the releasing machine before the tag is created. The
vulnerability scan is fail-closed: if `govulncheck` reports a reachable
vulnerability, do not publish — fix it or record the decision in the release
issue first.

CI and release builds use Go `~1.27.4`: at least 1.27.4, while accepting newer
1.27 patches. This security floor is independent of the development minimum in
`server/go.mod`. When raising it, update the Go workflows and the pinned Go
builder image in `Dockerfile` together so shipped binaries also receive the
fixes.

## Release notes

Release notes use GoReleaser's GitHub changelog to credit commit authors and
recognized co-authors between the previous and current tags. Keep all commits,
including documentation, tests, and chores, so their authors are credited too.
Squash commits take their message from the PR description, so co-authors are
recognized from the `Co-authored-by:` lines at its end.
Commit-subject `@` characters are separated from the following text with an HTML
comment; only the generated author mentions populate GitHub's Contributors list.

Every Go binary retains its compiler version in the standard Go build metadata;
use `go version -m <binary>` when auditing a downloaded release artifact.
