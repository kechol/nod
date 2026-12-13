---
paths:
  - "internal/config/**"
  - "cmd/nod/init.go"
---

# config.yaml

Every setting with its default and allowed values is listed in `docs/manual.md` ("Configuration"); spec §14 points
there.

- **R-038** Define a setting's type, default and allowed values in `internal/config/config.go` (`Default` and `Parse`). The `nod init` template and the manual copy them from there. (CONTRIBUTING.md "Where to make common changes"; internal/config/config.go, cmd/nod/init.go)
- **R-039** Have `config.Load` return `Default()` together with the error for a file that cannot be read or is invalid, and have the caller log it and go on with the defaults and the built-in hard rules only. A missing file is no error. (D-062; internal/config/config.go)
- **R-040** When the hook falls back to the defaults because `config.yaml` is invalid, set `RetentionDays` to 0, so that no events are removed on a retention the user did not choose. (cmd/nod/hook.go)
- **R-041** Keep fixed limits (8 examples per card, 24 hours for a pending, 500 characters per user message) in code, not in `config.yaml`. (D-064)
- **R-042** Let configured hard rules only add asks (`hard.ask`), with ids that are lowercase with hyphens and do not reuse a built-in id. (D-062, D-063; internal/hard/config.go)
