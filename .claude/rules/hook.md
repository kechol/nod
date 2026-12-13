---
paths:
  - "internal/hookio/**"
  - "cmd/nod/hook.go"
  - "cmd/nod/debugdump.go"
---

# The hook

The hook interface is in `docs/spec.md` §4 and the judging flow in §6. `docs/architecture.md` ("One `nod hook` run")
maps them onto the code.

- **R-052** Exit 0 from `nod hook` on every path, and send every error to `logErr`, which writes it to stderr and `errors.log`. (spec §4.3, P6; cmd/nod/hook.go)
- **R-053** Recover a panic in `hookio.Run`, log it and fall through. (internal/hookio/hookio.go)
- **R-054** Write to stdout only the allow decision of spec §4.3, or nothing. Never write a log line or a message there. (spec §4.3; internal/hookio/hookio.go)
- **R-055** Read at most `maxInput` bytes of stdin, decode `Common` first and then the event's own fields, and accept fields nod does not use. (internal/hookio/hookio.go)
- **R-056** Keep the order of spec §6: plan mode, normalization, built-in then configured hard rules, cards, mode, judge. Keep `decide` free of side effects, and let only `enforce` turn a judge allow into an allow. (spec §6; D-063; internal/hookio/flow.go)
- **R-057** Make no model call, network access or git run on paths 0–4 of spec §6, which finish in a few milliseconds. Compute facts and read earlier requests only on the path that calls the judge. (spec §6; D-080, D-084, D-086; internal/hookio/flow.go)
- **R-058** Record a request event at the end of every PermissionRequest, and create a pending when the call falls through. (spec §6, §7.1; internal/hookio/app.go)
- **R-059** Log a failure in the PostToolUse, Stop and SessionEnd handlers and go on with the next item; none of them stops the hook. (docs/architecture.md "Errors"; internal/hookio/app.go)
