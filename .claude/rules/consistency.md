# Keeping code, prompts and documents together

The table "Where to make common changes" in `CONTRIBUTING.md` lists which documents change with which code.

- **R-021** For a change listed in "Where to make common changes", update the code and every document in its row in the same commit. (CONTRIBUTING.md "Where to make common changes")
- **R-022** When the hook handles a new Claude Code event or changes a hook timeout, update the snippet `nod init` prints and spec §4.1 in the same commit. (spec §4.1; cmd/nod/init.go)
- **R-023** When a field of an event, a pending, `state.json`, a card or a proposal changes, update spec §8 in the same commit. (spec §8; internal/store/events.go, internal/store/pending.go, internal/store/state.go)
- **R-024** When a fact kind is added or changes meaning, update spec §6.2 and "What the judge receives" in `docs/manual.md` and `docs/manual.ja.md`. (spec §6.2; D-080; internal/store/events.go)
- **R-025** Keep `docs/manual.ja.md` saying what `docs/manual.md` says, and `README.ja.md` what `README.md` says, in the same commit. (AGENTS.md "Files")
