# Contributing to nod

How to build, test and change nod. What nod does is specified in [docs/spec.md](docs/spec.md), how the code is laid
out in [docs/architecture.md](docs/architecture.md), and the rules for documentation, decisions and commit
messages in [AGENTS.md](AGENTS.md); they apply to people as well as coding agents.

## Requirements

- Go, at the version in `go.mod`.
- `staticcheck` (`go install honnef.co/go/tools/cmd/staticcheck@2026.2.2`).
- macOS or Linux. nod uses `flock` and is not built for Windows.

## Build and check

```sh
go build ./cmd/nod          # the binary, in the current directory
go vet ./...
staticcheck ./...
go test -race ./...
gofmt -l internal cmd       # prints nothing when everything is formatted
```

CI runs the same build, vet, staticcheck and race tests on Ubuntu and macOS for every push to `main` and every pull
request (`.github/workflows/ci.yml`). On Ubuntu it also runs the bash differential test (see Tests).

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

- The bash differential test (`internal/hookio/bashdiff_test.go`) runs each command of the adversarial corpus and
  its own list in a real bash with an empty `PATH` and checks that every command bash runs is one of nod's units.
  It runs only when `NOD_BASH_DIFF` names a bash, or is `1` for the `bash` on `PATH`:

  ```sh
  NOD_BASH_DIFF=1 go test ./internal/hookio -run TestBashDifferential -v
  ```

  It skips commands that name a program by a path or write outside its temporary directory, and first runs each
  command in a restricted bash, which refuses any program given by a path. Add an accepted difference to
  `bashDiffKnown` with its reason.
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
| A built-in hard rule | `internal/hard/hard.go`, cases in `internal/hookio/adversarial_test.go` | spec §6.1, docs/manual.md and manual.ja.md (Hard rules) |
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
`nod version` comes from the tag.

The job runs in the `release` environment, which admits only `v*` tags. It pushes the cask with a short-lived token
from a GitHub App installed on `kechol/homebrew-tap` with contents write access: the App's Client ID is the
environment variable `HOMEBREW_TAP_APP_CLIENT_ID` and its private key the environment secret `HOMEBREW_TAP_APP_PRIVATE_KEY`.
