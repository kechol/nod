# Changelog

## 0.1.0 (2026-12-06)


### ⚠ BREAKING CHANGES

* **review:** fold nod learn and nod flag into nod review
* **config:** fix the example limit, pending TTL and message length in code
* **config:** drop hard.deny so nod never returns deny

### Features

* **card:** read, validate and write cards under a lock ([e60def8](https://github.com/kechol/nod/commit/e60def809e8b8954c8eb6f20800956bfdf02838a))
* **cli:** add nod card edit with validation and re-editing ([caf2524](https://github.com/kechol/nod/commit/caf252446073a66288bb90490d5de9d03ad7a2a7))
* **cli:** add nod explain to show units, keys, hard rules and cards ([75fdb7c](https://github.com/kechol/nod/commit/75fdb7c201113b04035a197dceb2f3db242dae0b))
* **cli:** add nod flag to report a wrong automatic allow ([2fd39c2](https://github.com/kechol/nod/commit/2fd39c21f953916b58d44e6a6f949d5c0efa8734))
* **cli:** add nod init to create config.yaml and print the hook snippet ([f7f15b4](https://github.com/kechol/nod/commit/f7f15b49a7cc526a6ea374205fb3028c4430a723))
* **cli:** add nod log to list requests joined with their outcomes ([d9852a5](https://github.com/kechol/nod/commit/d9852a5de09eb015341963b2321d859f3b647d01))
* **config:** drop hard.deny so nod never returns deny ([a294ea4](https://github.com/kechol/nod/commit/a294ea44e50bb11ffe950c16660ec6a430481f9c))
* **config:** fix the example limit, pending TTL and message length in code ([0beb0fd](https://github.com/kechol/nod/commit/0beb0fd4303c0d263cfb7fe30cc06552e6d6a2b5))
* **config:** load and validate config.yaml with hard.ask and hard.deny ([6a95b55](https://github.com/kechol/nod/commit/6a95b55c3406c9c9485a264050ed660640238a3e))
* **explain:** add --judge to run the judge on the explained command ([3a3990d](https://github.com/kechol/nod/commit/3a3990dca43b9ad60169e820278ad680621f6074))
* **hard:** add the nine built-in hard rules ([4d7b9d3](https://github.com/kechol/nod/commit/4d7b9d3700a41d9cc7e34c7b165106d5fbcdab9c))
* **hookio:** add denials with a reason to the attributed cards ([e130143](https://github.com/kechol/nod/commit/e130143c767cb7b89a7106728dbe38aa10d1dca7))
* **hookio:** complete the judging flow with cards, modes and the judge ([033fa2b](https://github.com/kechol/nod/commit/033fa2bc8ef27418c3a1f7595f431e0920f0f770))
* **hookio:** dispatch the five hook events and fall through on any failure ([5688a2f](https://github.com/kechol/nod/commit/5688a2ff5b8680438336437e68eb428ddd814dbe))
* **hookio:** normalize requests and apply hard rules before recording ([770eb8d](https://github.com/kechol/nod/commit/770eb8d17395da277153a4e2a698f8f0a631e06b))
* **hookio:** record each PermissionRequest as a request event ([33944c9](https://github.com/kechol/nod/commit/33944c9c0a63596d219fea6b880bd7601b6cc801))
* **hookio:** settle pending at Stop, expire old pending, store user context ([ec9144c](https://github.com/kechol/nod/commit/ec9144c02d063df0cb2ebcf4b31177ac07b772ca))
* **hook:** save raw hook inputs under NOD_DEBUG_DUMP=1 for field checks ([19bb19d](https://github.com/kechol/nod/commit/19bb19d6de8683eac3508a94937b3dc0b0031739))
* **judge:** build the judge prompt with fixed rules and delimited data ([c147ae7](https://github.com/kechol/nod/commit/c147ae7f6f38d9f2e4080e9c1b449b03d220fbe3))
* **judge:** call the Messages API with a forced tool and a timeout ([32bf584](https://github.com/kechol/nod/commit/32bf5842d8c3034bb3e0ba4722e6586f3bf6903b))
* **judge:** check the judge's answer and turn anything invalid into ask ([06beb34](https://github.com/kechol/nod/commit/06beb343c7d9bcc8dbb1c8ca3a964857aa07a838))
* **judge:** judge through the user's own claude -p by default ([b3cf23d](https://github.com/kechol/nod/commit/b3cf23d85038a44afa6532d0b95d3c4113f57000))
* **learn:** attribute outcomes to the keys of a request ([75fdcce](https://github.com/kechol/nod/commit/75fdcce339548ec730c153223cf7a0191a0eaed2))
* **learn:** collect new outcomes and flags by key after the learn position ([9b893de](https://github.com/kechol/nod/commit/9b893deb7339dec5f7200451657f479bd383a1d1))
* **learn:** drop proposed allow rules that only hard-rule examples support ([1b83d7d](https://github.com/kechol/nod/commit/1b83d7d657a3be7ba41c8bdcb8f8ec90624c9145))
* **learn:** generate card proposals from the collected evidence ([dc92aae](https://github.com/kechol/nod/commit/dc92aae46fda1bd268f664a7710a1844abcbfe5c))
* **learn:** learn through the user's own claude -p by default ([7393ce4](https://github.com/kechol/nod/commit/7393ce47f0d4f2de4e24ba233a487cdec181e739))
* **normalize:** key WebFetch by host and MCP tools by server and tool ([f745779](https://github.com/kechol/nod/commit/f7457795bc2d72d5e57ad5ded2124fc2b9f5d005))
* **review:** add nod review and nod learn ([aeee324](https://github.com/kechol/nod/commit/aeee32478741db4d8e5269e2874288480099daae))
* **review:** fold nod learn and nod flag into nod review ([33190d7](https://github.com/kechol/nod/commit/33190d728f1b7d1a5902cbe4d51a64fd21bab64a))
* **shell:** handle wrappers, xargs, bash -c, find -exec and cd ([fd7690e](https://github.com/kechol/nod/commit/fd7690e898f7244ec2e9f5ebd883fbf7461dd820))
* **shell:** resolve keys with the built-in subcommand table ([ffbd97c](https://github.com/kechol/nod/commit/ffbd97cfa7263403586485af25506b62c4973707))
* **shell:** walk the mvdan/sh syntax tree into units with an allowlist ([f4ae8a9](https://github.com/kechol/nod/commit/f4ae8a904bf0865921f8d92f122cadacc84784d7))
* **stats:** add nod stats with counts by key, reason and permission mode ([d9567b2](https://github.com/kechol/nod/commit/d9567b25aaaae14cfd7f59d48e0231e19657a5be))
* **stats:** add shadow agreement, automation rate and judge latency ([16ee225](https://github.com/kechol/nod/commit/16ee22560a7bd3dd7e7d635a57b2b8d9828f2071))
* **store:** create pending on fallthrough and settle it on PostToolUse ([bbfd899](https://github.com/kechol/nod/commit/bbfd899425372d10740bb86a412daf860104a1cc))
* **store:** create the data directory and append events as monthly JSONL ([5dd49c2](https://github.com/kechol/nod/commit/5dd49c26886c2455eed4e8cb780215de14b45e7b))
* **store:** remove event files past retention_days with nod gc and at SessionEnd ([d9fce02](https://github.com/kechol/nod/commit/d9fce027493b27b97e1ea92a2aad596def2fcd78))
* **store:** warn when cards or config.yaml change outside nod ([896effc](https://github.com/kechol/nod/commit/896effc6b62da524c199242f522da9cc4c478f7d))
* **transcript:** read user messages and tool answers from the transcript ([d44f887](https://github.com/kechol/nod/commit/d44f8871e231560d48b84dd05dea49f362d782c1))


### Bug Fixes

* **cli:** escape control characters in nod log output ([c93dbee](https://github.com/kechol/nod/commit/c93dbeed0708c8db754863148a2bc62cff9f86b3))
* **hard:** catch hidden sensitive paths and shell startup files ([adfac4a](https://github.com/kechol/nod/commit/adfac4aa3431eb38eb1de78496e3c2aee7168e7f))
* **hookio:** settle a subagent's pending from the subagent's own transcript ([5b8890f](https://github.com/kechol/nod/commit/5b8890f1193e77eccd52f20648ce9abf71ae5a33))
* **hookio:** tell the parser whether CDPATH is set ([ee77282](https://github.com/kechol/nod/commit/ee7728247c15b476a65c0f91ffb08be9bbc6770a))
* **judge:** keep the user's MCP servers, CLAUDE.md and settings out of claude -p ([1c3d63b](https://github.com/kechol/nod/commit/1c3d63b10159d2781643c1966a53b0f865aadf16))
* **normalize:** record the normalization decision and satisfy staticcheck ([6789801](https://github.com/kechol/nod/commit/6789801ff49c47cdb4666d0d86fc86df0c4400b4))
* **release:** start release-please at v0.1.0 ([4b7226a](https://github.com/kechol/nod/commit/4b7226aa21b6f6e7bd103a283ba190f383a6a1a1))
* **review:** escape an unparsable request time in the allows list ([e5d5fb2](https://github.com/kechol/nod/commit/e5d5fb2b9e53c5e4218e35be3d15601f784f7944))
* **review:** escape errors that carry a card key before printing them ([084c513](https://github.com/kechol/nod/commit/084c5131cf93848b825c8b5e0fe39633ed46bbd6))
* **review:** leave already flagged allows out of the review list ([47824b5](https://github.com/kechol/nod/commit/47824b50d9d75db3ca620fab7c164f00b31c1bb4))
* **shell:** close parser gaps where bash expands or evaluates hidden code ([84540d4](https://github.com/kechol/nod/commit/84540d44f90c8e6f35f88c014d99d737d34a4f10))
* **shell:** end a key at an unknown flag instead of guessing its arity ([e55b43a](https://github.com/kechol/nod/commit/e55b43ab4adfc4ec8d7c0b9e6c2c49f823375a06))
* **shell:** stop trusting cd results, substituted scripts and zsh grammar ([c4d4346](https://github.com/kechol/nod/commit/c4d434675f1c42afac4cdd16bc2562e40507f2b0))
* **store:** let unreadable pending files expire and be replaced ([59ac2ef](https://github.com/kechol/nod/commit/59ac2efea7223bbad62e915af4014c00cdbb4cc8))
* **transcript:** drop the note Claude Code appends after a denial reason ([fac2ebc](https://github.com/kechol/nod/commit/fac2ebc6b6eaaee54e7aa0560c815f6246355e4e))
* **transcript:** keep a call line that also holds "tool_result" as a call ([01cb003](https://github.com/kechol/nod/commit/01cb0035894bff8d6fa0b1ef694d39aa11ffe72b))
* **transcript:** leave lines Claude Code writes itself out of user messages ([3604578](https://github.com/kechol/nod/commit/36045781fa43b2af3bb4584ac17f5eabcf4ed4eb))
* **transcript:** tell the user's rejections from Claude Code's own ([ae6fb50](https://github.com/kechol/nod/commit/ae6fb504dd28de2f627890a063d183c93c71b610))


### Performance Improvements

* **transcript:** read the transcript backwards and stop at what is needed ([31cc9bf](https://github.com/kechol/nod/commit/31cc9bfc7640a770ded93c369712a4dd345c9963))
