# Contributing to nod

How to build, test and change nod. What nod does is specified in [docs/spec.md](docs/spec.md), how the code is laid
out in [docs/architecture.md](docs/architecture.md), and the rules for documentation, decisions and commit
messages in [AGENTS.md](AGENTS.md); they apply to people as well as coding agents.

## Requirements

- Go, at the version in `go.mod`.
- `staticcheck` (`go install honnef.co/go/tools/cmd/staticcheck@2026.2.2`).
- `govulncheck` (`go install golang.org/x/vuln/cmd/govulncheck@v1.11.0`).
- macOS or Linux. nod uses `flock` and is not built for Windows.

## Build and check

```sh
go build ./cmd/nod          # the binary, in the current directory
go vet ./...
staticcheck ./...
govulncheck ./...           # known vulnerabilities that nod's code reaches
go test -race ./...
gofmt -l internal cmd       # prints nothing when everything is formatted
```

CI runs the same build, vet, staticcheck, govulncheck and race tests on Ubuntu and macOS for every push to `main` and
every pull request (`.github/workflows/ci.yml`). It also runs the shell differential test (see Tests): with bash on
Ubuntu and with `/bin/zsh` on macOS. A separate job checks that `.github/workflows/actions.lock` matches the
workflows and that every pinned commit still verifies upstream; after changing a `uses:` line, run `gh actions-lock`.

## Tests

- No test reaches a real model. `cmd/nod` tests run each command against a temporary `HOME` and clear the API key
  and endpoint variables (`isolateHome` in `cmd/nod/hook_test.go`); the API caller is tested against a local HTTP
  server and the `claude` caller against a fake `claude` script (`internal/backend`).
- The judge and learning prompts are fixed by golden files. After changing a prompt on purpose, rewrite them and
  read the diff:

  ```sh
  go test ./internal/judge ./internal/learn -update
  git diff internal/judge/testdata internal/learn/testdata
  ```

- The shell differential test (`internal/hookio/shelldiff_test.go`) runs each command of the adversarial corpus and
  its own list in a real shell whose `PATH` holds only a stub, and checks that every command the shell runs is one of
  nod's units. zsh, which Claude Code uses on macOS, runs the command the way Claude Code does (`source`, then
  `eval`), once with its default options and once with options common in shell snapshots. A shell runs only when its
  variable names it, or is `1` for the one on `PATH`:

  ```sh
  NOD_BASH_DIFF=1 NOD_ZSH_DIFF=1 go test ./internal/hookio -run TestShellDifferential -v
  ```

  It skips commands that name a program by a path, change `PATH` or a loader variable, or write outside its
  temporary directory, and first runs each command in a restricted shell, which refuses a program given by a path
  and any write. Add an accepted difference to `shellDiffKnown` with its reason or the task that removes it; a listed
  case that no longer differs fails the test.
- `internal/transcript/testdata/session.jsonl` is a made-up transcript in Claude Code's format. Keep fixtures
  fictional: no real commands, paths, messages or keys (see "OSS and information handling" in AGENTS.md).

## Trying the hook by hand

Point `HOME` at a temporary directory so your real data directory and settings are not touched:

```sh
export HOME="$(mktemp -d)"
go run ./cmd/nod init
echo '{"session_id":"s1","cwd":"/tmp","permission_mode":"default","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"git push origin main"}}' \
  | go run ./cmd/nod hook
go run ./cmd/nod log
go run ./cmd/nod explain --cwd /tmp 'git push origin main'
```

An empty output from `nod hook` means the call falls through to the normal prompt.

## Where to make common changes

Update the documents listed with each change in the same commit.

| Change | Code | Documents |
|---|---|---|
| A CLI in the built-in key table | `internal/shell/keys.go` | spec §5.1 |
| A built-in hard rule | `internal/hard/hard.go`, cases in `internal/hookio/adversarial_test.go`, rule 3 of the learning prompt in `internal/learn/prompt.go` | spec §6.1, docs/manual.md and manual.ja.md (Hard rules), the learning golden files (see Tests) |
| A reason code | `internal/store/reason.go`, or `internal/normalize` for normalization reasons | docs/manual.md and manual.ja.md (Troubleshooting) |
| A `config.yaml` setting | `internal/config/config.go`, the template in `cmd/nod/init.go` | docs/manual.md and manual.ja.md (Configuration) |
| A command or option | `cmd/nod/main.go` (`commands`) and the command's file | docs/commands.md, README.md and README.ja.md |
| The judge or learning prompt | `internal/judge/prompt.go`, `internal/learn/prompt.go` | Golden files (see Tests) |

A change to behavior, the data layout, a public command or a dependency needs a line in `docs/decisions.md`
first; new terms go in `docs/glossary.md` before they are used. AGENTS.md describes both.

## Commits

Use the commit message format in AGENTS.md: a Conventional Commits subject, then `Why:` and `How:`, and `Decision:`
trailers for changes that carry a decision. One commit does one thing. Run `gitleaks git --staged` before
committing if you have it.

Dependabot opens a grouped pull request each week for the Go modules and for the GitHub Actions; an Actions update
also regenerates `.github/workflows/actions.lock`. Squash-merge it and rewrite the message in the same format (D-091).

## Releases

To release, run the `/release` skill: it checks that `main` is ready, runs the release checks and proposes the next
version from the Conventional Commits since the last `v*` tag (before 1.0 a breaking change or a feature bumps the
minor version). Then tag `main` and push the tag: `git tag -a vX.Y.Z -m vX.Y.Z && git push origin vX.Y.Z`. Only
repository admins can create `v*` tags (ruleset `version-creation`), and the tagged commit must be signed (ruleset
`version`) (D-079).

Pushing the tag runs `.github/workflows/release.yml`: the race tests, then GoReleaser, which builds `darwin` and
`linux` binaries for `amd64` and `arm64`, attaches the archives and `checksums.txt` to a GitHub release, and updates
the Homebrew cask in `kechol/homebrew-tap`. The release notes list the commits since the previous tag under
Breaking changes, Features, Bug fixes and Performance; other commit types are left out. The version printed by
`nod version` comes from the tag. Last, `actions/attest` attests every archive in `checksums.txt`, so a download can
be checked with `gh attestation verify <archive> --repo kechol/nod`. A published release is immutable: its assets
and tag can't change, so a broken release is followed by the next version (D-093).

The job runs in the `release` environment, which admits only `v*` tags. It pushes the cask with a short-lived token
from a GitHub App installed on `kechol/homebrew-tap` with contents write access: the App's Client ID is the
environment variable `HOMEBREW_TAP_APP_CLIENT_ID` and its private key the environment secret `HOMEBREW_TAP_APP_PRIVATE_KEY`.
