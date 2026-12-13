---
paths:
  - "**/*_test.go"
  - "**/testdata/**"
---

# Tests

How tests are organized is in `docs/architecture.md` ("Tests"), and how to run them, including the golden files and
the shell differential test, in `CONTRIBUTING.md` ("Tests").

- **R-086** Never reach a real model or the network. Run commands under `isolateHome`, test the API caller against an `httptest` server, and test the `claude` caller against a fake `claude` script. (CONTRIBUTING.md "Tests"; cmd/nod/hook_test.go, cmd/nod/judgeflow_test.go, internal/backend/cli_test.go)
- **R-087** Point `HOME` at `t.TempDir()` and set variables with `t.Setenv`, so that no test touches the real data directory. Keep the `TestMain` functions that move `TMPDIR` out of `/tmp`. (D-016; cmd/nod/hook_test.go, internal/hard/main_test.go, internal/hookio/main_test.go)
- **R-088** Fix the clock through `Now` or a package variable instead of depending on the time of the run. Restore a replaced package variable with `t.Cleanup`. (internal/hookio/deny_test.go, cmd/nod/tamper_test.go)
- **R-089** Name a test as a sentence in CamelCase without underscores, such as `TestInvalidAnswersAsk` or `TestHookEventsExitZeroSilently`. (internal/judge/check_test.go, cmd/nod/hook_test.go)
- **R-090** Write a table as `cases := []struct{…}` or a package-level `var <name>Cases`, loop with `for _, c := range`, and use `t.Run(c.name, …)` when cases have names. (cmd/nod/flow_test.go, internal/shell/parse_test.go)
- **R-091** Use only the standard library in tests, start every helper that takes `*testing.T` with `t.Helper()`, and do not call `t.Parallel`, since tests replace package variables and use `t.Setenv`. (cmd/nod/hook_test.go, cmd/nod/tamper_test.go)
- **R-092** When a change opens or closes a way around a check, add the command to `adversarialCases` with the reason it gets now; give a case that only the judge stops the task expected to stop it earlier, or `-`. (docs/architecture.md "Tests"; internal/hookio/adversarial_test.go)
- **R-093** Keep fixtures fictional with the placeholders the tests already use: `example.com` and other reserved domains, `203.0.113.0/24`, `/home/u` for a home directory and `/w` for a working directory. (AGENTS.md "OSS and information handling"; internal/hookio/adversarial_test.go, internal/transcript/testdata/session.jsonl)
