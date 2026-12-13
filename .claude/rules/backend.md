---
paths:
  - "internal/backend/**"
  - "internal/judge/**"
  - "internal/learn/**"
---

# Model calls

The two backends are described in `docs/spec.md` §6.2 and in D-054.

- **R-043** Choose the backend only in `backend.New`, from the top-level `backend` in `config.yaml`. (D-054, D-068; internal/backend/backend.go)
- **R-044** Run the `claude` backend from an empty temporary directory with every flag of D-054, D-055 and D-056. Each set is a separate layer, so keep all of them when one seems to cover another. (D-054, D-055, D-056; internal/backend/cli.go)
- **R-045** Remove `ANTHROPIC_API_KEY`, `NOD_ANTHROPIC_API_KEY`, `ANTHROPIC_BASE_URL` and `CLAUDECODE` from the environment of `claude -p`, and send the prompt on its stdin, not as an argument. (D-054; `childEnvDrop` in internal/backend/cli.go)
- **R-046** Call the Messages API with the tool forced through `tool_choice`, a strict tool, thinking disabled and SDK retries off. Treat a refusal or a reply without that tool call as an error. (D-037; internal/backend/backend.go)
- **R-047** Retry only a learning call, and only once, with `tool_choice: auto` after the model rejects forced tool use. The judge never retries. (D-046; the `autoFallback` argument of `backend.New`, cmd/nod/hook.go)
- **R-048** Read the API key only from `NOD_ANTHROPIC_API_KEY`, then `ANTHROPIC_API_KEY`, through `backend.ResolveAPIKey`. (D-054; internal/backend/backend.go)
- **R-049** When the backend cannot run (no `claude` command, or no key for `api`), make `shadow` and `enforce` behave like `record`, and log the notice at most once per local day through `state.json`. (D-038, D-054; internal/hookio/flow.go)
- **R-050** Bound every judge call by `judge.timeout_ms` and every learning call by two minutes. (D-054, D-094; internal/hookio/flow.go, cmd/nod/review.go)
- **R-051** Give the learning model each distinct example (command, decision, reason, flag) once with its count, at most 50, ask examples first, then the most frequent. The proposal file still keeps every piece of evidence. (D-047, D-088; internal/learn/prompt.go)
