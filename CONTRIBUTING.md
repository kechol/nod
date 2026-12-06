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
request (`.github/workflows/ci.yml`).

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
| A built-in hard rule | `internal/hard/hard.go` | spec §6.1, docs/manual.md and manual.ja.md (Hard rules) |
| A reason code | `internal/store/reason.go`, or `internal/normalize` for normalization reasons | docs/manual.md and manual.ja.md (Troubleshooting) |
| A `config.yaml` setting | `internal/config/config.go`, the template in `cmd/nod/init.go` | docs/manual.md and manual.ja.md (Configuration) |
| A command or flag | `cmd/nod/main.go` (`commands`) and the command's file | docs/commands.md, README.md and README.ja.md |
| The judge or learning prompt | `internal/judge/prompt.go`, `internal/learn/prompt.go` | Golden files (see Tests) |

A change to behavior, the data layout, a public command or a dependency needs a line in `docs/decisions.md`
first; new terms go in `docs/glossary.md` before they are used. AGENTS.md describes both.

## Commits

Use the commit message format in AGENTS.md: a Conventional Commits subject, then `Why:` and `How:`, and `Decision:`
trailers for changes that carry a decision. One commit does one thing. Run `gitleaks git --staged` before
committing if you have it.

## Releases

Releases are cut with release-please (D-078). On every push to `main`, `.github/workflows/release-please.yml` keeps
a release pull request that updates `CHANGELOG.md` and `.release-please-manifest.json` from the Conventional
Commits since the last release; before 1.0 a breaking change bumps the minor version. To release, merge that pull
request; the `/release` skill checks it first and follows the release afterwards. To choose a version, push a
commit whose body has the line `Release-As: X.Y.Z`.

Merging it makes release-please tag `vX.Y.Z` and create the GitHub release with the notes. The same job then
starts `.github/workflows/release.yml` on the tag: the race tests, then GoReleaser, which builds `darwin` and
`linux` binaries for `amd64` and `arm64`, attaches the archives and `checksums.txt` to that release, and updates the
Homebrew cask in `kechol/homebrew-tap`. Pushing a `v*` tag by hand runs the same workflow. The version printed by
`nod version` comes from the tag.

The release job runs in the `release` environment, which admits only `v*` tags. It pushes the cask with a
short-lived token from a GitHub App installed on `kechol/homebrew-tap` with contents write access: the App's Client
ID is the environment variable `HOMEBREW_TAP_APP_CLIENT_ID` and its private key the environment secret
`HOMEBREW_TAP_APP_PRIVATE_KEY`. release-please opens its pull request with `GITHUB_TOKEN`, so CI does not run on it;
the repository setting "Allow GitHub Actions to create and approve pull requests" must stay on.
