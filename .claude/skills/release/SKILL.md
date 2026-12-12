---
name: release
description: Prepare and check a release of nod. Proposes the next version from the Conventional Commits since the last `v*` tag, runs the release checks, gives the maintainer the tag command, and after the tag is pushed follows the Release workflow and checks the GitHub release, the Homebrew cask and `go install`. Never creates or pushes a tag. Use on "/release", "cut a release", "prepare the next release", "bump the nod version" or "check the release".
---

# release

nod is released by the maintainer pushing a tag `vX.Y.Z` on `main` (D-079). This skill proposes the version and checks
everything before the tag, then checks the result. It never creates, pushes, moves or deletes a tag, and never runs
GoReleaser.

## How a release happens

1. **This skill** checks `main`, runs the release checks and proposes `vX.Y.Z`.
2. The maintainer tags `main` and pushes the tag. Only repository admins can create `v*` tags (ruleset
   `version-creation`), and the tagged commit must be signed (ruleset `version`).
3. The tag runs `.github/workflows/release.yml` in the `release` environment: the race tests, then GoReleaser, which
   creates the GitHub release with notes grouped by commit type, attaches the archives and `checksums.txt`, and
   updates the cask in `kechol/homebrew-tap` (D-077); then `actions/attest` attests every archive listed in
   `checksums.txt` (D-093).
4. Releases are immutable once published: their assets and tag can't change, so a broken release is followed by the
   next version, never repaired.

nod has no version file and no `CHANGELOG.md`: GoReleaser sets the version from the tag (`-X main.version` in
`.goreleaser.yaml`), `go install` reads it from the module version, and the GitHub release holds the notes.

## Before the tag

### Pre-flight

Stop at the first check that fails and say which one:

1. **Clean and in sync.** On `main`, `git status --porcelain` prints nothing, and after `git fetch origin --tags`
   both `git rev-list --count origin/main..HEAD` and `git rev-list --count HEAD..origin/main` are 0.
2. **`gh` is signed in.** `gh auth status`.
3. **Something to release.** At least one commit since the last tag (or any commit before the first release).
4. **The release environment is ready.** `gh api repos/kechol/nod/environments/release` succeeds,
   `gh secret list --env release` lists `HOMEBREW_TAP_APP_PRIVATE_KEY` and `gh variable list --env release` lists
   `HOMEBREW_TAP_APP_CLIENT_ID`. Read names only; never print a value.
5. **CI on `main` is green.** `gh run list --branch main --workflow CI --limit 1` is a success on `origin/main`. A
   red or older run does not stop the skill, but say so before going on.

### Picking the next version

1. **Last tag:** `git describe --tags --match 'v*' --abbrev=0`. With no tag, this is the first release.
2. **Commits since:** `git log <tag>..origin/main --format='%h%x09%s%x00'` (the whole history for the first release).
3. **Classify** each subject as Conventional Commits, the same way the release notes group them in
   `.goreleaser.yaml`:
   - `!` before the colon (`feat(review)!:`) → breaking
   - `feat` → feature, `fix` → fix, `perf` → performance
   - anything else (`docs`, `refactor`, `test`, `build`, `ci`, `chore`, merge commits) → left out of the notes
4. **Highest wins:** breaking → major, feature → minor, fix or performance → patch. With none of these, say that the
   release would have empty notes and ask whether to release at all.
5. **Before 1.0** (major is 0), breaking and feature both bump the minor version.
6. **First release:** propose `v0.1.0`.

Print the plan before running the checks:

```text
Last tag:  v0.1.0 (main 9ae7a6d)
Commits:   24
  breaking:    1 (before 1.0, counts as minor)
  features:    5
  fixes:       3
  performance: 0
  left out:   15
Proposed:  v0.2.0 (minor)
```

Ask the user to confirm or give another version. Another version must be valid semver, greater than the last tag,
and not already a tag (`git rev-parse -q --verify refs/tags/vX.Y.Z` prints nothing).

### Release checks

Run these on `origin/main` (the clean `main` from pre-flight). If one fails, stop and show the output:

```sh
go mod tidy -diff
gofmt -l internal cmd          # must print nothing
go vet ./...
staticcheck ./...
govulncheck ./...
go test -race ./...
actionlint .github/workflows/*.yml
gh actions-lock --no-fix
goreleaser check               # without goreleaser: go run github.com/goreleaser/goreleaser/v2@<version in release.yml> check
```

### Handing over

Report the version, the commit, the plan above and each check with its result, and give the command for the
maintainer to run, with the commit filled in:

```sh
git tag -a vX.Y.Z -m vX.Y.Z <commit> && git push origin vX.Y.Z
```

Say that pushing the tag starts the release, which publishes it and cannot be undone by deleting the tag. If the push
is refused for a signature, the maintainer signs the tag (`git tag -s`) or checks that the commit is signed.

## After the tag

Once the maintainer says the tag is pushed:

1. **Release run:** `gh run list --workflow Release --limit 1` shows a run on `vX.Y.Z`; `gh run watch <id> --exit-status`.
2. **GitHub release:** `gh release view vX.Y.Z --json assets,body` has four archives
   (`nod_X.Y.Z_{darwin,linux}_{amd64,arm64}.tar.gz`), `checksums.txt`, and notes whose groups match the plan.
3. **Cask:** `gh api repos/kechol/homebrew-tap/contents/Casks/nod.rb --jq .content | base64 -d` names `X.Y.Z`.
4. **go install:** in a temporary directory with `GOBIN` set there,
   `go install github.com/kechol/nod/cmd/nod@vX.Y.Z` and run `nod version`; it prints `vX.Y.Z`. The module proxy can
   take a few minutes to see a new tag.
5. **Attestation:** in a temporary directory, `gh release download vX.Y.Z -p 'nod_X.Y.Z_linux_amd64.tar.gz'` and
   `gh attestation verify nod_X.Y.Z_linux_amd64.tar.gz --repo kechol/nod` succeed.

Report each step with its result. When the Release run failed, show the failing step and stop; rerunning it
(`gh run rerun <id>`) writes to the remote and needs the user's yes. If the release was already published (the
attestation step failed), a rerun fails in GoReleaser: say so, and that the release stands without the attestation
until the next version.

## Limits

- Never create, push, move or delete a tag, run `goreleaser release`, or edit a GitHub release.
- Every push, workflow run and remote change needs the user's yes, one at a time.
- A hotfix that must not include everything on `main` is out of scope; do it by hand.
