# Security policy

## Supported versions

Fixes go into the next release. Only the latest release is supported; upgrade with `brew upgrade --cask kechol/tap/nod` or
`go install github.com/kechol/nod/cmd/nod@latest`.

## Reporting a vulnerability

Report it privately on GitHub: open the repository's **Security** tab and choose **Report a vulnerability**
(<https://github.com/kechol/nod/security/advisories/new>). Don't open a public issue or pull request for it.

Include the output of `nod version`, the operating system, and the steps or the hook input that show the problem.
Replace commands, paths and messages from your own work with made-up ones. The discussion stays in the private
advisory until a fixed release is out.

## What counts

nod reduces Claude Code's permission asks; it is not a security boundary, and every failure falls through to the
normal ask ([docs/spec.md §10](docs/spec.md#10-safety)). Report, for example:

- a command that nod allows although a hard rule, the mode or the cards should have sent it to the normal ask,
  such as a shell construct that nod reads differently from bash or zsh;
- a way for text in a command, a file or tool output to make the judge or learning allow beyond a card's range
  without a human approving it;
- nod sending data beyond what [docs/spec.md §10.3](docs/spec.md#103-privacy) describes, or writing it outside
  its data directory.

A wrong allow that follows from a card a human approved, or a change to nod's files by an agent that the
`permissions.deny` rules from `nod init` would have stopped
([§10.2](docs/spec.md#102-protection-against-self-modification)), is not a vulnerability in nod; open an issue if
the behavior still looks wrong.
