---
paths:
  - "**/*.go"
---

# Go code

`CONTRIBUTING.md` ("Build and check") lists the checks. CI runs all of them except `gofmt`.

- **R-080** Format with `gofmt`; `gofmt -l internal cmd` prints nothing. (CONTRIBUTING.md "Build and check")
- **R-081** Wrap errors as `fmt.Errorf("<verb> <noun>: %w", err)` in lowercase, and name sentinel errors `ErrX`. (internal/hookio/hookio.go, internal/backend/backend.go)
- **R-082** Take the clock and the environment from the caller (`Now func() time.Time`, `Home`, `TmpDir`, `Path`, or a package variable that tests replace) instead of calling `time.Now` or `os.Getenv` inside the logic. (internal/hookio/app.go, cmd/nod/hook.go, cmd/nod/stats.go)
- **R-083** Name a fixed limit as a constant next to the code that applies it, such as `maxInput` or `MaxPromptExamples`. (D-064; internal/hookio/hookio.go, internal/learn/prompt.go)
- **R-084** Build for macOS and Linux only, and put code that differs by OS in `<name>_<goos>.go` files. (D-099; cmd/nod/tty_darwin.go, cmd/nod/tty_linux.go)
- **R-085** In a comment, give the reason or the invariant, and cite the spec section, principle or decision it rests on, such as `spec §7.2`, `P6` or `D-054`. (internal/backend/cli.go, internal/hookio/app.go, cmd/nod/hook.go)
