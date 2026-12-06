---
name: release
description: Check and follow a release of nod cut by release-please. Finds the open release pull request, shows its version and notes against the commits since the last tag, runs the release checks, and after the maintainer merges it follows the Release workflow and checks the GitHub release, the Homebrew cask and `go install`. Never merges, tags or publishes. Use on "/release", "cut a release", "prepare the next release" or "check the release".
---

# release

nod is released by release-please (D-078). This skill checks the release pull request before the maintainer merges
it, and checks the result afterwards. It never merges the pull request, creates or pushes a tag, or runs GoReleaser.

## How a release happens

1. On every push to `main`, `.github/workflows/release-please.yml` keeps one open pull request titled
   `chore(release): …`. It updates `CHANGELOG.md` and `.release-please-manifest.json` from the Conventional Commits
   since the last release (settings in `release-please-config.json`; before 1.0 a breaking change bumps the minor
   version).
2. The maintainer merges it.
3. release-please tags `vX.Y.Z` on the merge commit, creates the GitHub release with the notes, and starts
   `.github/workflows/release.yml` on the tag with `workflow_dispatch`.
4. That workflow runs the race tests and GoReleaser in the `release` environment, which adds the archives and
   `checksums.txt` to the release and updates the cask in `kechol/homebrew-tap` (D-077).

nod has no version file: GoReleaser sets the version from the tag (`-X main.version` in `.goreleaser.yaml`) and
`go install` reads it from the module version.

## Before the merge

### Pre-flight

Stop at the first check that fails and say which one:

1. **In sync with origin.** After `git fetch origin --tags`, `git rev-list --count HEAD..origin/main` is 0 on `main`.
2. **`gh` is signed in.** `gh auth status`.
3. **A release pull request is open.** release-please labels it `autorelease: pending`:
   `gh pr list --state open --label 'autorelease: pending' --json number,title,headRefName,url`. With none, check
   the last `Release Please` run (`gh run list --workflow 'Release Please' --limit 1`): a failure there is the
   problem to report. With no failure, there is nothing to release since the last tag.
4. **Its branch is current.** The pull request's base commit is `origin/main`
   (`gh pr view <n> --json baseRefOid`); otherwise wait for the `Release Please` run of the latest push.
5. **The release environment is ready.** `gh api repos/kechol/nod/environments/release` succeeds,
   `gh secret list --env release` lists `HOMEBREW_TAP_APP_PRIVATE_KEY` and `gh variable list --env release` lists
   `HOMEBREW_TAP_APP_CLIENT_ID`. Read names only; never print a value.

Also show the latest CI run on `main` (`gh run list --branch main --workflow CI --limit 1`). CI does not run on the
release pull request itself (release-please opens it with `GITHUB_TOKEN`), so this run is the one that covers the
code being released. A red run does not stop the skill, but say so first.

### Checking the version and notes

1. **Last tag:** `git describe --tags --match 'v*' --abbrev=0` (none before the first release).
2. **Commits since:** `git log <tag>..origin/main --format='%h%x09%s%x09%b%x00'` (the whole history for the first
   release; bodies hold newlines, so split on NUL).
3. **Expected bump**, by Conventional Commits: `!` before the colon or a `BREAKING CHANGE:` line → breaking;
   `feat` → feature; `fix` → fix; the rest do not drive the bump. Highest wins: breaking → major, feature → minor,
   fix → patch; before 1.0 breaking and feature both bump the minor version.
4. **Compare** with the pull request: its version (`.release-please-manifest.json` in `gh pr diff <n>`) must match
   the expected bump, and every `feat`, `fix` and breaking commit must appear in the new `CHANGELOG.md` section.
   A commit missing from the notes usually has a subject release-please could not parse; name it.

Print the result before anything else:

```text
Release PR: #12 chore(release): 0.2.0
Last tag:   v0.1.0
Commits:    24 (breaking 1, feat 5, fix 3, other 15)
Expected:   0.2.0 (minor; before 1.0 the breaking change counts as minor)
PR version: 0.2.0  ✓
Notes:      all 9 breaking/feat/fix commits listed  ✓
```

To release another version, the maintainer pushes a commit to `main` whose body has the line `Release-As: X.Y.Z`;
release-please then rewrites the pull request. Pushing it writes to the remote: show the commit and ask first.

### Release checks

Run these on `origin/main` (a clean worktree on `main`). If one fails, stop and show the output:

```sh
go mod tidy -diff
gofmt -l internal cmd          # must print nothing
go vet ./...
staticcheck ./...
go test -race ./...
actionlint .github/workflows/*.yml
gh actions-lock --no-fix
goreleaser check               # when goreleaser is installed; otherwise say it was skipped
```

Then report: the pull request URL, the version, the checks and their results, and that the maintainer merges it
(the release starts on merge and cannot be undone by closing anything).

## After the merge

Once the maintainer says it is merged:

1. **Release Please run:** `gh run list --workflow 'Release Please' --limit 1`, then `gh run watch <id> --exit-status`.
   The tag exists: `git fetch --tags && git rev-parse vX.Y.Z`.
2. **Release run:** `gh run list --workflow Release --limit 1` shows a `workflow_dispatch` run on `vX.Y.Z`;
   `gh run watch <id> --exit-status`. A run that waits forever on the environment means the tag does not match `v*`.
3. **GitHub release:** `gh release view vX.Y.Z --json assets,body` has four archives
   (`nod_X.Y.Z_{darwin,linux}_{amd64,arm64}.tar.gz`), `checksums.txt` and the notes from `CHANGELOG.md`.
4. **Cask:** `gh api repos/kechol/homebrew-tap/contents/Casks/nod.rb --jq .content | base64 -d` names `X.Y.Z`.
5. **go install:** in a temporary directory with `GOBIN` set there,
   `go install github.com/kechol/nod/cmd/nod@vX.Y.Z` and run `nod version`; it prints `vX.Y.Z`. The module proxy can
   take a few minutes to see a new tag.

Report each step with its result. When the Release run failed after the tag was created, the release has no
archives: show the failing step and stop. Rerun with `gh workflow run release.yml --ref vX.Y.Z` only after the user
says so.

## Limits

- Never merge the release pull request, create, move or delete a tag, run `goreleaser release`, or edit
  `CHANGELOG.md` or `.release-please-manifest.json` by hand; release-please owns them.
- Every push, workflow run and remote change needs the user's yes, one at a time.
- A hotfix that must not include everything on `main` is out of scope; do it by hand.
