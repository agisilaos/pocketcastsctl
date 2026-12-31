# Changelog

All notable changes to this project will be documented in this file.

The format is based on *Keep a Changelog*, and this project adheres to *Semantic Versioning*.

## [v0.7.0] - 2027-01-01

### Breaking changes

- `pc play`, `pause`, `resume` and `continue` now target this Mac. Use `pc web play 3` for browser playback. Omit the episode to pick interactively, and replace `pc status` with `pc now --offline`. See the [upgrade guide](https://github.com/agisilaos/pocketcastsctl/tree/v0.7.0#upgrading-from-v060) before updating scripts ([bbe8ff1](https://github.com/agisilaos/pocketcastsctl/commit/bbe8ff17fd7d618a7b32b746a3a1f70ffdcafe48), [2b48966](https://github.com/agisilaos/pocketcastsctl/commit/2b48966b617655b46e2a53d02ec056cd8ddcac7f), [48c5737](https://github.com/agisilaos/pocketcastsctl/commit/48c57370dd651b2e3456bc89b7db823a36f14edd)).
- Replace `queue api ls` with `pc queue` and `queue api remove` with `pc queue rm`. HAR tools, queue comparisons, browser tab listings and skip commands have been removed. Regenerate shell completions after upgrading ([c7e718c](https://github.com/agisilaos/pocketcastsctl/commit/c7e718cde1a360947f1e3700b3f0cbff87d17b53), [3d86551](https://github.com/agisilaos/pocketcastsctl/commit/3d8655166519832c1b283d12a2f6dd6d1b3ea9d4), [271f07f](https://github.com/agisilaos/pocketcastsctl/commit/271f07f85f63053d38838c263cc9224b2ef7c92a)).
- Use `pc setup` for guided sign-in and `pc auth verify` for verification. Configuration files are optional, sensitive values stay redacted and `doctor` shows repair suggestions directly ([1726024](https://github.com/agisilaos/pocketcastsctl/commit/1726024f3ef6d5922d4f3e7668286c8a36b5f349), [e11e687](https://github.com/agisilaos/pocketcastsctl/commit/e11e6876a2347cc9a2c419452af656554a21da4c), [727392a](https://github.com/agisilaos/pocketcastsctl/commit/727392ac4a757739452f5917e58e8c1e30a176ef), [bea9807](https://github.com/agisilaos/pocketcastsctl/commit/bea9807449f05e742d08819310be278d81449a14)).

### Added

- With mpv, resume from a position saved on this Mac or choose the Pocket Casts position when they differ. Local listening leaves synced progress unchanged ([f534521](https://github.com/agisilaos/pocketcastsctl/commit/f534521e842e2d4e24b67152151a882c2f538c8f), [e9a6473](https://github.com/agisilaos/pocketcastsctl/commit/e9a6473212a38ef7b898caa81c111490d49bfd32)).
- See podcast names and a summary of visible episodes in the terminal. Choose an episode interactively with `pc queue rm` and preview changes with `--dry-run` ([f8d58d2](https://github.com/agisilaos/pocketcastsctl/commit/f8d58d2694763a99384345249c750f0880916488), [4b2a937](https://github.com/agisilaos/pocketcastsctl/commit/4b2a9378fb00ea1752d7fd417a6fc9be9c1c44e5), [e0f6950](https://github.com/agisilaos/pocketcastsctl/commit/e0f695094c9b5d8715a0e5e5fa54bf4dff3123e9)).
- Search help examples by command or output column and generate schemas, typed models and validators for JSON reports ([559c058](https://github.com/agisilaos/pocketcastsctl/commit/559c05891b0faadd8a88bbd7c72cd78e0e39c6a9), [8873908](https://github.com/agisilaos/pocketcastsctl/commit/887390892da351d6d510c04b2ed39020168f3e20), [f69bba7](https://github.com/agisilaos/pocketcastsctl/commit/f69bba711c3ac0ce685766a71d5d8f0af31e7d22), [292064a](https://github.com/agisilaos/pocketcastsctl/commit/292064a4c838205d736438ec3e88e2b64c86f98c)).

### Fixed

- Web playback checks the public episode link and the selected episode before confirming playback. Chrome reuses the current episode page to avoid losing a click during reload. If confirmation fails, check `pc web status` before retrying ([599e967](https://github.com/agisilaos/pocketcastsctl/commit/599e967859d5905baed3821e81dd3ccd39bfe8de), [6163f5b](https://github.com/agisilaos/pocketcastsctl/commit/6163f5b1b1dafec7cccc2caae460acb1866aa464), [0c07aec](https://github.com/agisilaos/pocketcastsctl/commit/0c07aec856287ef7301de5cc2cb315f4e612ea4e)).

## [v0.6.0] - 2026-12-29

### Breaking changes

- More commands exit 1 if they cannot finish printing a report or confirmation. Sign-in, settings changes and local playback can still succeed. Check the result before retrying ([09fb660](https://github.com/agisilaos/pocketcastsctl/commit/09fb660a717c1d63d56d97d61949900fdd964897), [12fadf4](https://github.com/agisilaos/pocketcastsctl/commit/12fadf4f6993f2e5907ae207067d7ac6517955b9), [c68104a](https://github.com/agisilaos/pocketcastsctl/commit/c68104a1f97c694319988e1ebf4594b9b7aaf08e)).
- `queue api rm` rejects episode IDs containing line breaks. Pass each ID as a separate argument ([bcb4fd2](https://github.com/agisilaos/pocketcastsctl/commit/bcb4fd20ee87b9f8bd77fe163bfeed2f9f2db82d)).

### Added

- Filter Up Next by podcast, publication date, presence of an audio URL or repeated entries. Count matches or page through them with `--offset` and `--limit` ([fd6fd1c](https://github.com/agisilaos/pocketcastsctl/commit/fd6fd1c129df3f0d20410e2ebcd0dd9ac6a638e2), [2d2b0d7](https://github.com/agisilaos/pocketcastsctl/commit/2d2b0d7c15c0747832e0eaa58a3721e144e7667a)).
- See which shows fill your queue, group episodes by publication period and find the positions of repeated episodes with `queue api shows`, `queue api periods` and `queue api repeats`. Use `queue api stats` for an overview ([c00bba7](https://github.com/agisilaos/pocketcastsctl/commit/c00bba739dac7e4e3d38c66b0db57f9dec786b33), [c3c3851](https://github.com/agisilaos/pocketcastsctl/commit/c3c385182e920de18a3380023525ac07fca1a0fc), [ca349e4](https://github.com/agisilaos/pocketcastsctl/commit/ca349e4c7c4664a30554606f26c1b7c9905c65dc)).
- Choose columns for queue and HAR reports, add headers to tab-separated output or export one JSON object per line with `--jsonl`. Queue columns include playback progress and repeat counts ([b5b3445](https://github.com/agisilaos/pocketcastsctl/commit/b5b3445a1689679814f627339276d60d6fe531d1), [57629bf](https://github.com/agisilaos/pocketcastsctl/commit/57629bf73f53d4f91dadfd0c3f01d4e492e4544e), [1a769d7](https://github.com/agisilaos/pocketcastsctl/commit/1a769d79ada7887552dc8764cf49fcaa794caa5e)).
- Search commands and examples, compare flags and look up JSON fields or plain output layouts offline. Try `pocketcastsctl help --examples queue` ([ac8458a](https://github.com/agisilaos/pocketcastsctl/commit/ac8458ae2ec312e0f52732c34591cb737c998094), [eda13af](https://github.com/agisilaos/pocketcastsctl/commit/eda13afbc8aeb2fe725d0bf739bcbf50c0daaf8c), [8e926f9](https://github.com/agisilaos/pocketcastsctl/commit/8e926f99a67db25e7a761bfa04a561dd5064f2e8), [f851c8e](https://github.com/agisilaos/pocketcastsctl/commit/f851c8e9a8057b03f27ebb8d214c9fddcfb458fe), [5711bc6](https://github.com/agisilaos/pocketcastsctl/commit/5711bc67cc51f2aad38dc06cf29a00d6b14931fb)).
- Search diagnostic codes with `doctor explain --list` and see what to check next ([1e13a62](https://github.com/agisilaos/pocketcastsctl/commit/1e13a62ca1c984ffa6eda260413fafd2704af9d2), [35d266b](https://github.com/agisilaos/pocketcastsctl/commit/35d266b02756c5810a88a6208bc29cd709e49726)).
- Analyze a HAR file or standard input offline. Filter requests, count HTTP statuses and compare response times and transfer sizes across hosts ([f97fb6c](https://github.com/agisilaos/pocketcastsctl/commit/f97fb6c30c53b2b713d4c47f852f948508475045), [aa48f7e](https://github.com/agisilaos/pocketcastsctl/commit/aa48f7eb3be0fc9bedc1029af806cec48fafa3c5), [94f1e3c](https://github.com/agisilaos/pocketcastsctl/commit/94f1e3ca25935b5c26fe77c2c93b7737a4fbbe78), [bc1c477](https://github.com/agisilaos/pocketcastsctl/commit/bc1c477142af5c1963ebcc652088043a101b8425)).

### Changed

- Large queues require fewer episode copies when listing entries or choosing what to play ([d63bf65](https://github.com/agisilaos/pocketcastsctl/commit/d63bf65141532ec86999bfdf815fb44b8837a101), [ee91354](https://github.com/agisilaos/pocketcastsctl/commit/ee9135446e07744eef10b8f107f21f10427e92c8)).
- Fish and Zsh show more detail about completion choices. Column suggestions continue after a comma ([c918a45](https://github.com/agisilaos/pocketcastsctl/commit/c918a45a6521e6120a04e350ac30967302087f3e), [0fda77b](https://github.com/agisilaos/pocketcastsctl/commit/0fda77bf28f58da35f815f3bd7f1f7db89c51ce7), [bda88d8](https://github.com/agisilaos/pocketcastsctl/commit/bda88d8bb217cfd79b91bed5ed52183b013af955)).

### Fixed

- Keep saved playback progress when the queue also reports a zero offset ([7498ab6](https://github.com/agisilaos/pocketcastsctl/commit/7498ab685e9456fc4bf914a0926a41df2dd38e66)).
- `har redact` now masks comments, filenames, server addresses and cache validators while preserving numeric precision ([36a8a19](https://github.com/agisilaos/pocketcastsctl/commit/36a8a1963e276d6709eab5efe9335ab374258216)).

## [v0.5.0] - 2026-12-27

### Breaking changes

- Scripts now get exit code 1 when the CLI cannot finish writing a plain report, a generated shell script, a version or config path, or a queue preview. Check the exit code before using the output ([0a51f57](https://github.com/agisilaos/pocketcastsctl/commit/0a51f57ddecd6b20e41c5c09dccf8be14352891c), [d9d535c](https://github.com/agisilaos/pocketcastsctl/commit/d9d535c5059387aa52323c12368b37c4730ca517), [4a8d093](https://github.com/agisilaos/pocketcastsctl/commit/4a8d0932e54398378a0e7c127f7b0aaf541a8189), [620601b](https://github.com/agisilaos/pocketcastsctl/commit/620601b0ce03e44600b50fe66d7093e4e408c3eb), [d41864c](https://github.com/agisilaos/pocketcastsctl/commit/d41864c07f407d20dde57c0321f7e1b3d97b4f6f)).
- A Web Player action or HAR export can succeed even when the command exits 1 because it could not print the confirmation. Check the player or the destination file before retrying ([ce778e7](https://github.com/agisilaos/pocketcastsctl/commit/ce778e7e0c2b2f7769ddc8176313acb25fd7f60f), [dcbfb00](https://github.com/agisilaos/pocketcastsctl/commit/dcbfb00a9c40e0d16c4f4aea3a319eb301d2255c)).
- Plain output from `auth`, `setup` and `doctor` replaces embedded tabs and line breaks with spaces. Use `--json` to preserve those characters ([65902ad](https://github.com/agisilaos/pocketcastsctl/commit/65902adb8957fe13c6c82b733461c5f359b23ba3)).
- API endpoints containing only whitespace or slashes are rejected before sign-in or queue access. Unset `POCKETCASTS_API_BASE_URL` to use the saved or default endpoint ([38bb82d](https://github.com/agisilaos/pocketcastsctl/commit/38bb82d58fb758dc0881a2d032968feccf683de1)).
- `queue api add` now rejects a blank episode UUID or a mix of `--episode-json` and individual episode flags. Choose one input format ([94037c1](https://github.com/agisilaos/pocketcastsctl/commit/94037c1bbd6ad4bac535682b8ae87fb380898dbb)).

### Fixed

- A failed sign-in no longer deletes credentials another profile uses. New sessions without an account ID or email get separate credentials, and a delayed sign-in can no longer undo a legacy logout ([db99b86](https://github.com/agisilaos/pocketcastsctl/commit/db99b868b3bf76ebbbc28b4c9603f5a15b7a0979), [c8e1ac3](https://github.com/agisilaos/pocketcastsctl/commit/c8e1ac35835368a866032821f74462d07f73d54e), [155c668](https://github.com/agisilaos/pocketcastsctl/commit/155c668d103ee8c243effd72e57733303eae55cf)).
- Sign-in respects server retry delays during validation. Time spent answering prompts no longer consumes the deadline for saving credentials ([da286f1](https://github.com/agisilaos/pocketcastsctl/commit/da286f104266a9da89b99b08c9eb55a9b669e246), [c7e754a](https://github.com/agisilaos/pocketcastsctl/commit/c7e754a25201e8a98daa4015298f57bd01d81fe6)).
- Configuration reports hide sensitive API URLs. Download errors omit signed media URLs, and Up Next errors omit server rejection bodies ([9838b60](https://github.com/agisilaos/pocketcastsctl/commit/9838b6062b28de5872aa9771c4df56d1606f9cde), [14c273d](https://github.com/agisilaos/pocketcastsctl/commit/14c273d382fe2fbb523dbc0f41eded0e4ccaff7c), [a079efd](https://github.com/agisilaos/pocketcastsctl/commit/a079efd0b7826bfa248126f4a1eb7c6d9ae81140)).
- `har redact` rejects incorrectly capitalized protected fields before replacing the output file, even when the correctly spelled field is also present ([1951e76](https://github.com/agisilaos/pocketcastsctl/commit/1951e760bdaa132fb71b690c0498ad29c17e044b)).
- Episode pickers and queue removal stop before reading a choice if the menu or confirmation prompt is incomplete. A partial confirmation cannot authorize a removal ([f8b4d8d](https://github.com/agisilaos/pocketcastsctl/commit/f8b4d8dc01cc0e472bffce352dca2647cab9fb59), [ddb1d0b](https://github.com/agisilaos/pocketcastsctl/commit/ddb1d0b861976e8890d95e7b29580e262a343a12), [75de5ed](https://github.com/agisilaos/pocketcastsctl/commit/75de5ed9c10366f920755e8425416807c111f372)).
- `now --interactive` preserves input across nested commands, shows every selectable suggestion and stops if the dashboard cannot be printed in full ([4208b41](https://github.com/agisilaos/pocketcastsctl/commit/4208b41e2f3d6958cadde9fe4b55686507e98d78), [b6634ca](https://github.com/agisilaos/pocketcastsctl/commit/b6634cac36ae9753aae1c2a20f789b2aa233a3fc), [6582e57](https://github.com/agisilaos/pocketcastsctl/commit/6582e5706503ea48fbebe91fdd72a7f73efedf3b)).
- Conflicting saved positions within the same second no longer cause an episode to appear resumable. Local playback also preserves the exact profile path when locating state and locks ([7c0d3c4](https://github.com/agisilaos/pocketcastsctl/commit/7c0d3c4cfcf5bdccc6d58fb258dee62298e0563f), [c68e995](https://github.com/agisilaos/pocketcastsctl/commit/c68e9951a10c6ed5615463844d3eec3aa804a73a)).
- Queue responses keep large integers exact and preserve repeated JSON keys ([61447b4](https://github.com/agisilaos/pocketcastsctl/commit/61447b4b1d99cbf3e8a91b4dc2a3b57252934951)).

## [v0.4.0] - 2026-12-26

### Breaking changes

- **Custom profiles** now keep separate playback records. If you set `POCKETCASTS_CONFIG`, end v0.3.0 `now --watch` with Ctrl-C and pause scheduled dashboard checks. Let playback finish or quit the player directly. Avoid the old CLI’s `now` and `local` commands, including `stop`, `resume` and shortcuts with `--local`. Even `local status` and `local stop` can delete an unrelated `state.json` beside your config or the config itself if it has that name. See the [upgrade guide](https://github.com/agisilaos/pocketcastsctl/tree/v0.4.0#upgrading-from-v030) ([514001b](https://github.com/agisilaos/pocketcastsctl/commit/514001bf136ecd9f1f6f61b9bd35100b7a5af4fe)).
- When an episode has a usable saved position and `mpv` is missing, `local play` and `local pick` now exit 1 and leave playback unchanged. Install `mpv` to resume or pass `--from-start` to start over ([8817079](https://github.com/agisilaos/pocketcastsctl/commit/8817079cb39c800f427d3c29be4df3bf5ed4393e)).
- If stdout reports a failed or short write for JSON or raw queue output, an otherwise successful command now exits 1. Check whether the action took effect before retrying ([31baf76](https://github.com/agisilaos/pocketcastsctl/commit/31baf76087dff8147c967d71146e02d56a1f9b04)).
- `local pick` and `queue api add` reject extra arguments. Quote multiword titles. `doctor` and `now` reject `--json` combined with `--plain`, and `now` rejects negative `--max-updates` values ([e643f57](https://github.com/agisilaos/pocketcastsctl/commit/e643f578043bcf80121c396ea969f90d695c277d), [0d17845](https://github.com/agisilaos/pocketcastsctl/commit/0d17845d5c72868e7d0a32922099630a9df56a7a), [15646d2](https://github.com/agisilaos/pocketcastsctl/commit/15646d2ccfa54a9d5c43be153cb3b8122630b554), [0cfb31d](https://github.com/agisilaos/pocketcastsctl/commit/0cfb31de8563e54c2361648fe5b13d3d61baefdd)).
- If the CLI relies on legacy `api_headers` for authentication, conflicting `Authorization` values now block access. Remove conflicting entries, including keys that differ only in case ([22ff330](https://github.com/agisilaos/pocketcastsctl/commit/22ff3309d410959e1c307eaece0d2b8c192db108)).

### Added

- `local status` identifies the player while playing or paused. JSON and plain output include `player` alongside `title` ([9af29f6](https://github.com/agisilaos/pocketcastsctl/commit/9af29f6cc99b7a6ff19ae7d095cad048cb7b13e4)).
- If a command only partially updates a saved session, `auth` error reports include `persistence_outcome` in JSON and plain output. Check `auth status` before retrying ([ceb5bad](https://github.com/agisilaos/pocketcastsctl/commit/ceb5bad22228a7eb5d76752f43ba6a916989467a)).

### Changed

- `now --verify-auth` can verify a session even if Up Next is unreadable. In `now --json`, a failed credential lookup sets `auth.status` to `unavailable`. A missing session still reports `missing` ([8cb37fa](https://github.com/agisilaos/pocketcastsctl/commit/8cb37fa5f44a6668e1244a7528180974cb241d6a)).
- Up Next reads use separate time limits for listings, playback and checks. Cached queue results are scoped to the request and its queue ([413f114](https://github.com/agisilaos/pocketcastsctl/commit/413f1147202fb0d0500719aa9f51939374943bb7), [da70a61](https://github.com/agisilaos/pocketcastsctl/commit/da70a6131d631b30651c2566e84165b308ec7a90)).
- Shell completions hide incompatible flags for playback, pickers, diagnostics and the dashboard. Regenerate your completion script to pick up the changes ([ba3bce1](https://github.com/agisilaos/pocketcastsctl/commit/ba3bce1ecd95d027d9e64c4404811d7d24ba5ade), [e0a1d20](https://github.com/agisilaos/pocketcastsctl/commit/e0a1d20855425e5edb4c676ce082b4c1f2e99b90)).

### Fixed

- `local status --plain` and `now --plain` keep titles with tabs or line breaks in one field. Interactive pickers keep each episode on one row ([db02317](https://github.com/agisilaos/pocketcastsctl/commit/db02317a43d815f7c2722fa38ace961114ffe92d), [93f63a8](https://github.com/agisilaos/pocketcastsctl/commit/93f63a8c74c0dce93c841504824cefe6161eaf46)).
- `auth status` warns about expired tokens. `now` shows when a token has less than a minute left and explains how to replace a rejected environment token ([a8c8c14](https://github.com/agisilaos/pocketcastsctl/commit/a8c8c14459abaaf46889e1f15b061178cda68248), [bcd9b9c](https://github.com/agisilaos/pocketcastsctl/commit/bcd9b9c3b9f300210fec5a26940cacea55871a44), [fe8b993](https://github.com/agisilaos/pocketcastsctl/commit/fe8b993c8478c037d66c22a607df9f69fcbf6fbc)).
- `now --watch` picks up saved session changes between updates. Concurrent browser preference changes and config initialization share the session lock so they cannot restore an old session after logout ([635670e](https://github.com/agisilaos/pocketcastsctl/commit/635670eff122502eda8f9c95c31a69d9fae971a4), [22ff330](https://github.com/agisilaos/pocketcastsctl/commit/22ff3309d410959e1c307eaece0d2b8c192db108)).
- Local playback controls recheck the player’s identity before sending signals. Ctrl-C cancels startup before launch. If the player has already launched, the CLI finishes saving its state or stops it ([61c255b](https://github.com/agisilaos/pocketcastsctl/commit/61c255b76f53ff14fe8220e6011fd09fa8404e9b), [a2edeb6](https://github.com/agisilaos/pocketcastsctl/commit/a2edeb6d8653175b48529f60415153dff938e695)).
- After navigating to an episode, the CLI checks the Web Player URL before clicking Play. Native Chrome control also checks the tab ID. Dia no longer treats an ended episode as proof that playback started ([38deb99](https://github.com/agisilaos/pocketcastsctl/commit/38deb994a675ea60262d7b32e879bf7f5cb877b8), [495d4e5](https://github.com/agisilaos/pocketcastsctl/commit/495d4e5fd51b2c6c12c5601254a7db488bd2fc79)).
- Explicit browser choices take precedence over a saved app. When you select a known browser by application name, the CLI uses that browser’s controls ([d6930b0](https://github.com/agisilaos/pocketcastsctl/commit/d6930b0c6c913edebe7ca3e17e452c0f4691f5e3), [04c01a7](https://github.com/agisilaos/pocketcastsctl/commit/04c01a70bf0a8e5b620215dc293c5f4e800331ef)).
- Episode selection and Web Player links now handle stray spaces around episode IDs ([cae8031](https://github.com/agisilaos/pocketcastsctl/commit/cae8031a139662d6110e0cf88de7b0048c593e85)).
- Web Player searches skip hidden episodes and find matches beyond the first 100 links. Playback controls skip disabled buttons ([8965078](https://github.com/agisilaos/pocketcastsctl/commit/8965078125edfea8120aa99397432465d0836d0e), [07aeb95](https://github.com/agisilaos/pocketcastsctl/commit/07aeb9564777b6dc491d02e57b02874e4fdf8a67), [7cf71f8](https://github.com/agisilaos/pocketcastsctl/commit/7cf71f852361223fe4c59dd07cbea25e4a51e75c)).
- `queue api dedupe` now detects duplicate episode IDs that differ only in case. When it finds duplicates, it exits 1 without writing. Use `--dry-run` to preview which occurrences would be removed ([2c4d165](https://github.com/agisilaos/pocketcastsctl/commit/2c4d165baf2aaab38985f242e48fb12839cb9a8f)).
- When positive saved positions disagree, both the unplayed and in-progress picker filters exclude the episode, even if the conflicting values appear in one record ([2c4d165](https://github.com/agisilaos/pocketcastsctl/commit/2c4d165baf2aaab38985f242e48fb12839cb9a8f), [1162225](https://github.com/agisilaos/pocketcastsctl/commit/1162225943f903238766dfa56f4c7a3817915b6f)).
- `har redact` masks page titles and validates endpoint metadata. Check older exports for sensitive titles before sharing. For filenames starting with a hyphen, use a relative path such as `./-input.har` ([6ef30df](https://github.com/agisilaos/pocketcastsctl/commit/6ef30dfec79bcf6a11e41e6925fc4be349d79b82), [ab0fe1c](https://github.com/agisilaos/pocketcastsctl/commit/ab0fe1c883370212e099b2bc542c8ace174a69dd), [f576f0e](https://github.com/agisilaos/pocketcastsctl/commit/f576f0ea44f2eb9eb21da64ff49110d533c8748b)).

## [v0.3.0] - 2026-12-26

### Breaking changes

- Removed seven deprecated commands. Replace `ls`, `pick`, `rm`, `login`, `auth sync`, `auth tabs` and `auth clear` with their [supported alternatives](https://github.com/agisilaos/pocketcastsctl/blob/main/docs/automation.md#removed-aliases) before upgrading. The removed commands now exit with status 2 ([013bc06](https://github.com/agisilaos/pocketcastsctl/commit/013bc0689da1c13c8c7334dd70d4ae8c4993f4d8)).
- Filtered queue listings retain their original queue positions. Ambiguous selectors exit with status 2. Use `index:7` to select a specific queue position or `id:UUID` to identify an episode explicitly ([961cffc](https://github.com/agisilaos/pocketcastsctl/commit/961cffc93375cee476a16887bd4c72aff4fba4d7), [a084677](https://github.com/agisilaos/pocketcastsctl/commit/a08467716f1752ce005f4b6ae96c6a3fa8013b54)).
- `queue --json` and `queue api ls --json` now exit with status 1 and empty stdout when the queue cannot be parsed. A valid empty queue still returns `[]` and exits successfully. Use `--raw` to inspect the original response ([576addf](https://github.com/agisilaos/pocketcastsctl/commit/576addfdb95bb13d084ff42df96f933b3e8805ea)).
- `queue ls` rejects unexpected positional arguments and conflicting output formats before accessing the browser. Use `--search` for titles and choose at most one of `--json` and `--plain` ([84d1270](https://github.com/agisilaos/pocketcastsctl/commit/84d1270fa45f7edb2417703680dcb9dd89758d38)).

### Added

- Continue unfinished episodes with `pocketcastsctl continue`. Preview saved progress with `--dry-run` or resume locally with `--local` and `mpv`. The interactive picker shows remaining time and refreshes your choices if Up Next changes while you decide ([ecd4bb7](https://github.com/agisilaos/pocketcastsctl/commit/ecd4bb70b0817ab5ac59efa51137bbd251b2e240), [f868c62](https://github.com/agisilaos/pocketcastsctl/commit/f868c62f3f149f349f4f810db2aa9622cccc124d)).
- Play episodes by title in the Web Player or locally. Use `pocketcastsctl play "Design Engineering"` or add `--local` immediately after `play`. Multiple matches let you choose an episode interactively ([961cffc](https://github.com/agisilaos/pocketcastsctl/commit/961cffc93375cee476a16887bd4c72aff4fba4d7)).
- Use shorter everyday commands including `queue`, `play`, `pause`, `resume`, `stop`, `status`, `next` and `prev`. An optional `pc` shortcut is available for Bash, Zsh and Fish ([8661f65](https://github.com/agisilaos/pocketcastsctl/commit/8661f656be6f7417219a8058a3b324400caa6ea8)).
- Queue listings now display podcast names and adapt to the width of your terminal, keeping episode titles readable in smaller windows ([bb43901](https://github.com/agisilaos/pocketcastsctl/commit/bb439018e9b03bcab509f892e7d736b5edefdf09)).
- Guided setup can switch to email and password when it cannot import a browser session, without requiring you to restart setup ([78414e5](https://github.com/agisilaos/pocketcastsctl/commit/78414e51a0fa23cbe8c53e6a118407e5b1e4c7e0)).

### Changed

- Setup can verify your Pocket Casts account even when Web Player automation is unavailable. JSON and plain reports for `setup`, `setup run` and `setup verify` now include `api_verified` so scripts can distinguish successful verification from skipped sign-in. Use `setup check` or `doctor` for strict browser diagnostics ([40af7cf](https://github.com/agisilaos/pocketcastsctl/commit/40af7cfd3c2730a2457f7234f03888d1467a0054)).
- Plain queue output keeps each episode on one tab-separated line, even when titles contain tabs or line breaks. Ambiguous short episode IDs expand to full UUIDs ([f94bc41](https://github.com/agisilaos/pocketcastsctl/commit/f94bc4155e661222c4a89f37c8b448419216e5c6), [961cffc](https://github.com/agisilaos/pocketcastsctl/commit/961cffc93375cee476a16887bd4c72aff4fba4d7)).
- When saved progress is invalid or inconsistent, `continue` identifies the affected queue position and explains why playback cannot start ([7f955fe](https://github.com/agisilaos/pocketcastsctl/commit/7f955fe0b931d77f3f40b5596988158b23ae7281)).
- Empty queues and searches with no matches now display distinct messages and recovery suggestions ([b484c6f](https://github.com/agisilaos/pocketcastsctl/commit/b484c6f1b236b29d087805b6f6c9586b3f67a6a1)).
- Reorganized the README around everyday listening, with dedicated guides for authentication, playback, queue management, automation, configuration, shell completion and troubleshooting ([1197ad0](https://github.com/agisilaos/pocketcastsctl/commit/1197ad0edfa9d338146cfe86e091caefc0fe1bd5)).

### Fixed

- Episode searches now handle Unicode titles consistently across queue listings and playback selection ([a4f96f5](https://github.com/agisilaos/pocketcastsctl/commit/a4f96f5466cab599470a0d32bdcb870c6cb7661e)).
- Queue and local pickers no longer treat episodes with conflicting saved progress as unplayed ([d5e7e02](https://github.com/agisilaos/pocketcastsctl/commit/d5e7e02c7be9d7b7aa8e0ff55f294aa517f7d1bb)).
- Web Player commands recognize browser aliases consistently and preserve your selected browser in recovery instructions ([9c42411](https://github.com/agisilaos/pocketcastsctl/commit/9c424119fbb116826d3e6cfa911064a4e9a8e1e1), [779852c](https://github.com/agisilaos/pocketcastsctl/commit/779852cc8e66f7b28a497c1a526be12e48169620)).
- Authentication errors now explain how to replace a rejected `POCKETCASTS_ACCESS_TOKEN` and provide recovery instructions appropriate to the sign-in failure ([4dbbd29](https://github.com/agisilaos/pocketcastsctl/commit/4dbbd298816e724acab1f526b6882071ac5c0106), [f5ef57b](https://github.com/agisilaos/pocketcastsctl/commit/f5ef57b7b75fba88ba63305db64797856712d38c)).
- Cancelled Web Player startup attempts no longer trigger additional playback retries ([5bda1cd](https://github.com/agisilaos/pocketcastsctl/commit/5bda1cd1d8cee2ca2422c85f3dba8b177e87ed37)).

## [v0.2.0] - 2026-12-25

### Breaking change

- Queue reordering is now preview-only. If `queue api bump`, `move`, or `dedupe` would change Up Next, the command exits with status 1 before writing. This protects your queue from interrupted rebuilds and concurrent edits. Use `--dry-run` to preview changes. Commands that would leave the queue unchanged still succeed ([a0e7640](https://github.com/agisilaos/pocketcastsctl/commit/a0e7640344f418888cf11955e30db0541b5678f0)).

### Added

- On macOS without `mpv`, local playback can start compatible MP3, AAC and M4A episodes before the download finishes. When the server supports verified byte ranges, playback can skip large MP3 artwork or fetch M4A metadata from the end of the file ([f19bcd3](https://github.com/agisilaos/pocketcastsctl/commit/f19bcd3f78c9334d8843f9e57aa8fd81321f13dc), [f6d1759](https://github.com/agisilaos/pocketcastsctl/commit/f6d17599c523e3f81cee42b18134daf8c012eb73), [42ad2b8](https://github.com/agisilaos/pocketcastsctl/commit/42ad2b87781036023f4e2bc07782c3a0784cc33e), [98b4439](https://github.com/agisilaos/pocketcastsctl/commit/98b4439ce59cab00b55e69d3a9513eeeb9fa21a2)).
- Set `POCKETCASTS_UP_NEXT_CACHE=1` to reuse encrypted, account-specific queue snapshots for up to five seconds on macOS and Linux. Only listings and one-shot dashboards use the cache. Fresh reads remain the default ([fb20ce7](https://github.com/agisilaos/pocketcastsctl/commit/fb20ce7465b10fc4deac8022b90e96f29354ef6c)).

### Changed

- `now --watch` counts collection and display time toward the refresh interval. It skips missed updates and respects server backoff. This can increase request frequency at the same interval ([f149ac1](https://github.com/agisilaos/pocketcastsctl/commit/f149ac1d3e41460a3ac854725ae2fd30078ffc62)).
- Chrome commands use native Apple Events and report missing tabs sooner when the tab list is stable. Dia verifies playback after the click. The CLI avoids clicking again when the first click may have succeeded ([0eb55b3](https://github.com/agisilaos/pocketcastsctl/commit/0eb55b3201977b148a19b612c332fb0454b0ec5e), [2f1a424](https://github.com/agisilaos/pocketcastsctl/commit/2f1a424a6593faac4d21e5f2ce2c8ddce906128e), [3440ccd](https://github.com/agisilaos/pocketcastsctl/commit/3440ccdc52c3645110c0eb81e76570b9308768fe)).
- Saved sessions load through one macOS Keychain helper process. Login and token exchange now require a direct API endpoint without a query string or fragment ([73082d8](https://github.com/agisilaos/pocketcastsctl/commit/73082d8418023e0e5f185f9eced1ed3d01e2659a)).
- Large Up Next responses and HAR files take less work to parse. Dropped Up Next reads get a quick retry without repeating queue changes ([35d041e](https://github.com/agisilaos/pocketcastsctl/commit/35d041e8dbd1f178e12149436d05548aee069b1c), [910faae](https://github.com/agisilaos/pocketcastsctl/commit/910faae0c8b0eca21b910ac71b78e88c222a1768), [1f231dd](https://github.com/agisilaos/pocketcastsctl/commit/1f231ddf794b69f8a7a350a70577cb1c08808074)).

### Fixed

- Stopping a paused local player no longer resumes audio during shutdown ([741ae47](https://github.com/agisilaos/pocketcastsctl/commit/741ae47fd3a7d82cd5c3fdf7752731ce2283ad05)).
- Bash, Zsh and Fish completions now agree on nested commands, flags and values ([98bd2bd](https://github.com/agisilaos/pocketcastsctl/commit/98bd2bdd13045db22f407aca9275db364e72d862)).

## [v0.1.8] - 2026-10-11

This release tightens validation of command arguments and help topics. Existing supported commands and saved configuration remain compatible; no configuration migration is required.

### Fixed

- Honored safety flags such as `--dry-run` and `--help` after positional arguments, and validated `local pause`, `resume`, and `stop` arguments before changing playback state ([78c42e0](https://github.com/agisilaos/pocketcastsctl/commit/78c42e0ac2f9b6c1e62aca5926fc1cbb19c482fb), [13b8534](https://github.com/agisilaos/pocketcastsctl/commit/13b8534779c49d3609989c5b331bb40d11be15ee)).
- Prevented an in-flight authentication refresh from restoring a logged-out session or overwriting a replacement session, and cleared all accepted spellings of saved auth fields during cleanup ([67d0cec](https://github.com/agisilaos/pocketcastsctl/commit/67d0cec29d6083ccf5f9b20dd8b849774f687a1c), [6f0aa58](https://github.com/agisilaos/pocketcastsctl/commit/6f0aa5881f82fe9e2bc31a3dc963bf66eb72c9da)).
- Made auth status and diagnostics agree on whether credentials are configured without exposing tokens to observation callers, and preserved case-sensitive API endpoint paths and queries when checking saved-session identity ([#20](https://github.com/agisilaos/pocketcastsctl/pull/20), [#24](https://github.com/agisilaos/pocketcastsctl/pull/24), [5cb092f](https://github.com/agisilaos/pocketcastsctl/commit/5cb092f454f2008a250146bbf302e628d799986a)).
- Preserved authoritative Up Next membership and order when responses also contain unrelated episode metadata, and counted saved progress only for distinct episodes actually in the queue ([9c302f7](https://github.com/agisilaos/pocketcastsctl/commit/9c302f7ae48376cde40ddf186474acae8ec44179), [20f43ae](https://github.com/agisilaos/pocketcastsctl/commit/20f43aead3b6ae4e2b0d066987535332a708df26)).
- Started queue operation deadlines after interactive selection or confirmation, and kept fallback picker menus off UUID-only `--no-play` output ([bb626de](https://github.com/agisilaos/pocketcastsctl/commit/bb626ded552e639a6d1d7e2a835e590136666e14), [03583da](https://github.com/agisilaos/pocketcastsctl/commit/03583dab7095af1e496df189417539e98c422740)).
- Made `web login --browser` launch the explicitly selected browser despite an inherited application override, and rejected unsupported Web actions before browser execution ([db138be](https://github.com/agisilaos/pocketcastsctl/commit/db138bee43503bc074959e9cb6874ec93f9da982), [#22](https://github.com/agisilaos/pocketcastsctl/pull/22)).
- Preserved warnings and failures in aggregate setup reports, and made Doctor guidance distinguish transient auth failures, verification timeouts, and failed repairs ([#27](https://github.com/agisilaos/pocketcastsctl/pull/27), [#28](https://github.com/agisilaos/pocketcastsctl/pull/28)).
- Rejected invalid or trailing help-topic arguments consistently, aligned help with supported options, and corrected Fish completion flags and completion installation instructions ([#23](https://github.com/agisilaos/pocketcastsctl/pull/23), [a160850](https://github.com/agisilaos/pocketcastsctl/commit/a1608503dc32467b02a7b53ae49990e4f7d886eb), [f8b44dc](https://github.com/agisilaos/pocketcastsctl/commit/f8b44dcf3be6de6f313bd40f172b609186992cab)).
- Made HAR summary and GraphQL analysis use consistent host filtering and operation classification, excluding ordinary JSON, malformed bodies, and batch arrays from GraphQL results ([#25](https://github.com/agisilaos/pocketcastsctl/pull/25)).
- Updated the configured Homebrew tap branch from its own history during publication, and documented the supported source-checkout installation command ([6950cb4](https://github.com/agisilaos/pocketcastsctl/commit/6950cb4e157d637ec46f20909e4479be4aa0883e), [b948f62](https://github.com/agisilaos/pocketcastsctl/commit/b948f62022ee7d3ce685f4cd85846205a508499f)).

Live Chrome and Safari playback-state verification remains incomplete, as documented in the roadmap. This release does not claim full live-browser parity ([e49fb56](https://github.com/agisilaos/pocketcastsctl/commit/e49fb564d4d39ea871ba7b398c126df5f485b4ec)).

## [v0.1.7] - 2026-09-01

No supported command or output schema was removed. Commands that previously ignored unsupported Web flags or attempted to replace an environment-sourced API session now fail with explicit usage or safety errors.

### Added

- Added richer Web Player snapshots to `web status` and `now`, including episode identity, observed progress, coherent playback states, explicit Safari and Dia support, and player-scoped actions that cannot accidentally trigger episode-card controls ([#1](https://github.com/agisilaos/pocketcastsctl/pull/1)).

### Changed

- Made managed local playback safer and more reliable by identifying player processes by PID and process birth, serializing lifecycle operations, validating persisted state, and reconciling CLI and `now` snapshots through one controller ([#7](https://github.com/agisilaos/pocketcastsctl/pull/7)).
- Kept temporary browser, URL, and API environment overrides out of persisted configuration, added `config show --saved`, preserved unknown configuration fields, and kept recovery commands available when configuration cannot be loaded ([#11](https://github.com/agisilaos/pocketcastsctl/pull/11), [#12](https://github.com/agisilaos/pocketcastsctl/pull/12)).
- Centralized Up Next requests and parsing so queue commands recognize known empty queues, retain progress and repeated occurrences, preserve raw responses, and let verified `now` output derive authentication and queue status from the same observation ([#17](https://github.com/agisilaos/pocketcastsctl/pull/17), [#18](https://github.com/agisilaos/pocketcastsctl/pull/18)).
- Standardized release preparation around reviewed, traceable changelog notes, a single strict validation gate, reproducible dry-run artifacts, and validated Homebrew formula rendering ([#15](https://github.com/agisilaos/pocketcastsctl/pull/15)).

### Fixed

- Prevented login and browser import from reporting a successful replacement while an environment-sourced API session remains active, with explicit recovery guidance for dormant saved sessions ([#9](https://github.com/agisilaos/pocketcastsctl/pull/9)).
- Made every authentication command reject conflicting `--json` and `--plain` output flags consistently before credential or browser work begins ([#10](https://github.com/agisilaos/pocketcastsctl/pull/10)).
- Preserved account, email, and expiry metadata for valid JWT payloads that require Base64URL padding while retaining opaque-token support and existing identity precedence ([#16](https://github.com/agisilaos/pocketcastsctl/pull/16)).
- Made each Web subcommand reject unsupported flags, conflicting output modes, and trailing arguments before browser setup ([#8](https://github.com/agisilaos/pocketcastsctl/pull/8)).
- Made Escape and Ctrl-C cancel interactive `fzf` selection instead of unexpectedly opening the numbered fallback prompt, while retaining fallback for actual picker failures ([#13](https://github.com/agisilaos/pocketcastsctl/pull/13)).
- Preserved the selected occurrence of repeated episodes through Up Next filtering, interactive selection, and queue reordering instead of silently moving the first matching episode ([#14](https://github.com/agisilaos/pocketcastsctl/pull/14)).

## [v0.1.6] - 2026-08-24

### Added

- Added browserless Pocket Casts API authentication with terminal login, explicit Chrome/Dia/Safari session import, and account-scoped macOS Keychain storage.
- Added applied doctor repairs with `doctor --fix --apply` while keeping suggestion-only fixes as the default.
- Added Up Next reordering and cleanup with `queue api bump`, `queue api move`, and `queue api dedupe`, including dry-run support.

### Changed

- Improved authentication lifecycle handling with proactive access-token refresh, one retry after authorization failures, explicit logout, and one-release compatibility aliases.
- Expanded command, integration, API, authentication, browser-import, release-script, and help-contract coverage.

### Fixed

- Made release checks portable on stock macOS GitHub runners and enforced version/changelog agreement before tagging.

### Security

- Made HAR redaction fail closed for malformed or unsupported payloads and expanded sensitive-field coverage before captures are shared.
- Kept passwords, raw browser cookies, and access/refresh tokens out of command output and JSON configuration.

## [v0.1.5] - 2026-02-19

- fix(release): repair notes generation pipeline (918530b)
- chore(fmt): gofmt completion script changes (3150723)
- fix(cli): keep doctor structured output stderr-quiet (f609a7d)
- fix(cli): scope fish completion flags by command path (36552e5)
- fix(cli): enforce exclusive queue api ls output modes (eaeb9ea)
- docs(cli): remove deprecated start from canonical help list (e2d367c)
- fix(cli): accept doctor explain --json after code (66e9b23)
- chore(release): generate notes from commit titles and bodies (7351ff9)
- feat(cli): add staged setup subcommands for interactive and agentic onboarding (e4cd5cb)
- feat(cli): introduce setup command and deprecate start alias (e867f4b)
- feat(cli): add start json mode, dry-run plays, interactive now, and richer completions (50db3b2)
- test(scripts): add failure-path coverage and refresh README runbook (beca3b3)
- test(cli): add integration smoke suite for core commands (2f1a4d7)
- refactor(cli): split queue/local/auth/doctor/help commands and centralize output helpers (3c46501)

## [v0.1.4] - 2026-02-14

- chore: add release preflight, docs drift checks, and core package tests (7863c48)
- test+refactor: harden now flow, stabilize output contracts, dedupe auth helpers (4835f6b)
- feat(now): add beautiful now-playing cockpit with watch mode (ec94198)
- feat(cli): add doctor explain, picker filters, and plain output modes (1bd48c9)
- feat(cli): add start flow and auth verify with typed auth service (35f1138)

## [v0.1.3] - 2026-02-13

- docs: clarify local playback resume behavior and mpv requirement (69035c2)
- feat(local): start local playback from Pocket Casts progress (39ef803)
- fix(auth): make refresh select API-verified token candidates (9fb3e36)
- ux(doctor): add explicit quick/full progress messaging (cccacd5)
- fix(auth): make status warn when token validity is unverified (bf415aa)
- feat(auth): add non-interactive auth refresh mode (1775b4d)
- docs(cli): surface full doctor flags in root help (177afca)
- test(cli): add golden snapshots and doctor/auth ux coverage (ad7387b)
- feat(ux): add doctor modes and guided auth refresh flow (e303036)
- fix(ux): validate auth in doctor and add 401 recovery guidance (2bcbd28)
- feat(ux): add doctor, task-based help, and consistent status output (6066877)
- feat(cli): retry read-only browser control operations (b379ba8)
- feat(cli): add transient retries for web status and queue fetches (f3013d6)
- feat(auth): add safe auth status diagnostics command (065f095)
- test(cli): enforce stdout/stderr contract for core flows (9ba6472)
- docs: add v0.1.3 roadmap with acceptance criteria (1eca4f9)
- test(cli): add regression tests for help, aliases, and safe rm (48cbff2)

## [v0.1.2] - 2026-02-12

- feat(cli): add leaf-level help topics for subcommands (6a8851b)
- docs: update CLI help, safety, and env override usage (2fcdd82)
- feat(config): support POCKETCASTS_* env overrides (5b7c706)
- feat(cli): add safe confirmation flow for queue api rm (bb1a53e)
- feat(cli): add config path/show with secret redaction (cc5947f)
- feat(cli): add structured help and deprecate top-level shortcuts (16b0833)

## [v0.1.1] - 2026-02-12

- chore: remove trailing whitespace in queue types (9e83d3f)
- feat: headless queue api with serverModified and headers (cb14b2c)
- chore: harden token discovery (d1bc0b7)
- fix: prefer fresh tokens and add api defaults (caf74f2)
- feat: output polish and ci (c5491d5)
- chore: fix tap formula path quoting (88d7a46)

## [v0.1.0] - 2026-01-12

### Added
- Initial `pocketcastsctl` CLI for Pocket Casts Web Player control on macOS (browser automation).
- Queue API helpers (`queue api ls/add/rm/play/pick`) using observed Web Player endpoints.
- Local playback commands (`local pick/play/pause/resume/stop/status`) with mpv/afplay fallback and state tracking.
- HAR utilities (`har summarize/graphql/redact`) for traffic analysis.
- Config file support with `config init` and browser/auth helpers (`auth login/sync/tabs/clear`).
- Release tooling (`Makefile`, `scripts/release.sh`), version metadata, and Homebrew tap automation.
