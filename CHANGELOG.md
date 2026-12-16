# Changelog

All notable changes to this project will be documented in this file.

## [0.11.0](https://github.com/svg153/reclaimit/compare/v0.10.0...v0.11.0) (2026-12-16)


### Features

* **artifacts:** inventory active versioned installs ([#165](https://github.com/svg153/reclaimit/issues/165)) ([990d287](https://github.com/svg153/reclaimit/commit/990d287af084ad9de648118bffac2df75152be03))
* **classify:** add git-aware safety classifier for agent artifacts ([#146](https://github.com/svg153/reclaimit/issues/146)) ([72f8143](https://github.com/svg153/reclaimit/commit/72f8143f2b13993b1a7f61c81493ed4b8f4974e8))
* **clean:** record quarantine outcomes in local history ([#215](https://github.com/svg153/reclaimit/issues/215)) ([b20a5af](https://github.com/svg153/reclaimit/commit/b20a5af51a62b5a49d82c039354478c9e171e363))
* **cli:** export target-based cleanup plans ([#213](https://github.com/svg153/reclaimit/issues/213)) ([5708c8c](https://github.com/svg153/reclaimit/commit/5708c8c173485edade2112e843fa0e7f1ebb3edf))
* **cli:** expose explicit Docker provider inventory ([#166](https://github.com/svg153/reclaimit/issues/166)) ([fde6a47](https://github.com/svg153/reclaimit/commit/fde6a4714bc7cc975fd5ee8dfa624b371e4bdcbc))
* **cli:** redact anonymous rule outputs ([#198](https://github.com/svg153/reclaimit/issues/198)) ([33c818e](https://github.com/svg153/reclaimit/commit/33c818ee853e2b63b8ed1cf3db4bc157463fbf87))
* **history:** add bounded cleanup journal retention ([#216](https://github.com/svg153/reclaimit/issues/216)) ([984a0db](https://github.com/svg153/reclaimit/commit/984a0db93aef88aa8d53650eeb182b7d23ffb18c))
* **history:** add versioned cleanup journal store ([#214](https://github.com/svg153/reclaimit/issues/214)) ([1851edd](https://github.com/svg153/reclaimit/commit/1851edd79e141cf232379f9e874db222975ae00f))
* **history:** inspect private cleanup journal ([8d1d766](https://github.com/svg153/reclaimit/commit/8d1d766c946ea95bd3895631400f142fa4f5b503))
* **history:** restore quarantined cleanup safely ([7534754](https://github.com/svg153/reclaimit/commit/7534754502891cb0e157385cdd1e1938e3d0e7e1)), closes [#170](https://github.com/svg153/reclaimit/issues/170)
* **mcp:** add bounded overview and list tools ([272a383](https://github.com/svg153/reclaimit/commit/272a3835a65bf33068e4dcd6097e9db1a185fc78))
* **mcp:** add confined inspect and explain tools ([300a2de](https://github.com/svg153/reclaimit/commit/300a2dee5172450f0b760156db758e6031689f1a))
* **mcp:** bootstrap read-only stdio server ([8bd8288](https://github.com/svg153/reclaimit/commit/8bd8288922e4cfd14aeb9426d5c5318aa121dbd1))
* **policy:** add typed safety evaluation vocabulary ([#204](https://github.com/svg153/reclaimit/issues/204)) ([951cc54](https://github.com/svg153/reclaimit/commit/951cc54159aa76b13580ebb69401379d3e53928e))
* **policy:** bind plans to policy fingerprints ([#205](https://github.com/svg153/reclaimit/issues/205)) ([c049d0d](https://github.com/svg153/reclaimit/commit/c049d0d663f365b27a304bf79a853e7329fd0a0d))
* **process:** define injectable activity evidence ([#208](https://github.com/svg153/reclaimit/issues/208)) ([f417e80](https://github.com/svg153/reclaimit/commit/f417e80c2ff274e473e000d802a0d6214319e3c4))
* **process:** inspect Linux process contexts ([#209](https://github.com/svg153/reclaimit/issues/209)) ([a2133b5](https://github.com/svg153/reclaimit/commit/a2133b505409dff60281460ce7795de5af2ece8a))
* **providers:** add read-only Docker inventory API ([#166](https://github.com/svg153/reclaimit/issues/166)) ([c18f268](https://github.com/svg153/reclaimit/commit/c18f268255183161d7b211c6f64167ae915f18bb))
* **sarif:** export repository hygiene findings ([#221](https://github.com/svg153/reclaimit/issues/221)) ([971d066](https://github.com/svg153/reclaimit/commit/971d066169a0ff98d0667f013b410b7869b33524))
* **scanner:** add curated ecosystem artifacts ([#199](https://github.com/svg153/reclaimit/issues/199)) ([daae8b7](https://github.com/svg153/reclaimit/commit/daae8b766d93d8668a5552f2eec12f3c9ff7ea6c))
* **scanner:** add field-evidence cache and agent-artifact categories ([#143](https://github.com/svg153/reclaimit/issues/143)) ([95a44d8](https://github.com/svg153/reclaimit/commit/95a44d8fe645d29b271bdd8c94c84b4475e47ecf))
* **scanner:** add opt-in AI agent artifact paths ([#165](https://github.com/svg153/reclaimit/issues/165)) ([9ceca1a](https://github.com/svg153/reclaimit/commit/9ceca1a6a38726b53c85f111464aab979f61e4d6))
* **scanner:** add project keep and review controls ([#207](https://github.com/svg153/reclaimit/issues/207)) ([013f713](https://github.com/svg153/reclaimit/commit/013f713a56b98b30003a37718838bd0a688185e9))
* **scanner:** add project policy vocabulary ([#206](https://github.com/svg153/reclaimit/issues/206)) ([ff7d311](https://github.com/svg153/reclaimit/commit/ff7d31101bbec3f51ebe29a9c27647f7e5d27190))
* **scanner:** add target-based selection API ([#212](https://github.com/svg153/reclaimit/issues/212)) ([373172e](https://github.com/svg153/reclaimit/commit/373172e5419732e17b06506af2cfdc832b232a82))
* **scanner:** add versioned rule catalog schema ([#190](https://github.com/svg153/reclaimit/issues/190)) ([c5675ec](https://github.com/svg153/reclaimit/commit/c5675ec09ff62647762f36bf774a6f3cdc916137))
* **scanner:** apply local rule packs during analysis ([#195](https://github.com/svg153/reclaimit/issues/195)) ([938725e](https://github.com/svg153/reclaimit/commit/938725ec21b8918b4590895d9ae28e7e7d4d100c))
* **scanner:** bound total traversal work ([3f38975](https://github.com/svg153/reclaimit/commit/3f38975ab75edcc7b0cec62a8b6e828e41e6fb1c))
* **scanner:** classify process activity for inactive projects ([#210](https://github.com/svg153/reclaimit/issues/210)) ([5e7e05d](https://github.com/svg153/reclaimit/commit/5e7e05d5a31bf9c29b40fd831171c82e4af870d3))
* **scanner:** explain rule matches and exclusions ([#197](https://github.com/svg153/reclaimit/issues/197)) ([d17aa6c](https://github.com/svg153/reclaimit/commit/d17aa6c173db1655300ea94d16be951a59a788e2))
* **scanner:** revalidate custom rules before clean ([#196](https://github.com/svg153/reclaimit/issues/196)) ([7ffaab0](https://github.com/svg153/reclaimit/commit/7ffaab0aa7598feb92e5aaec1b71dc085867f3e1))
* **scanner:** validate local rule packs ([#194](https://github.com/svg153/reclaimit/issues/194)) ([04288c2](https://github.com/svg153/reclaimit/commit/04288c2954d1ee227e882aa55f735fa2ab398d66))
* **scanner:** version reports and cleanup plans with catalog ([#192](https://github.com/svg153/reclaimit/issues/192)) ([d7c8272](https://github.com/svg153/reclaimit/commit/d7c8272b7a5e9d9464bb1473a36b541cebfe6514))


### Bug Fixes

* **classify:** protect local worktree data ([#185](https://github.com/svg153/reclaimit/issues/185)) ([3209218](https://github.com/svg153/reclaimit/commit/3209218fc08d73f19d34f938ddf09791557bc3fc))
* **classify:** review orphan and cached remote evidence ([#188](https://github.com/svg153/reclaimit/issues/188)) ([480dc82](https://github.com/svg153/reclaimit/commit/480dc82c726d2c7cb57134f1aed798b56a3d4e22))
* **clean:** recheck process activity before quarantine ([#211](https://github.com/svg153/reclaimit/issues/211)) ([eddf052](https://github.com/svg153/reclaimit/commit/eddf0522475732f212ae2841995b7b77aaa22a74))
* **clean:** unify fail-closed admission and path containment ([#187](https://github.com/svg153/reclaimit/issues/187)) ([68528c9](https://github.com/svg153/reclaimit/commit/68528c9064be7fa701477276c0d8fc9cdfa7270f))
* **scanner:** require project evidence for broad names ([#186](https://github.com/svg153/reclaimit/issues/186)) ([ef04b7c](https://github.com/svg153/reclaimit/commit/ef04b7c274f61b85a5b6d9240225237bc5d78687))

## [0.10.0](https://github.com/svg153/reclaimit/compare/v0.9.0...v0.10.0) (2026-09-16)


### Features

* add reviewable cleanup plans ([#132](https://github.com/svg153/reclaimit/issues/132)) ([1da9f53](https://github.com/svg153/reclaimit/commit/1da9f530a105c9745f68d3e6103272f947503359))
* report inactive projects for review ([#130](https://github.com/svg153/reclaimit/issues/130)) ([0892194](https://github.com/svg153/reclaimit/commit/0892194f965c4451a1a8c014100539f77e723b2a))

## [0.9.0](https://github.com/svg153/reclaimit/compare/v0.8.0...v0.9.0) (2026-09-15)


### Features

* compare versioned JSON reports ([#128](https://github.com/svg153/reclaimit/issues/128)) ([4a5926c](https://github.com/svg153/reclaimit/commit/4a5926caa882876f3de18a3cf4d988524811dfbb))

## [0.8.0](https://github.com/svg153/reclaimit/compare/v0.7.0...v0.8.0) (2026-09-15)


### Features

* add anonymous local reports ([#126](https://github.com/svg153/reclaimit/issues/126)) ([9222a69](https://github.com/svg153/reclaimit/commit/9222a694d3df6705be011c9c8f28fb794498ece8))

## [0.7.0](https://github.com/svg153/reclaimit/compare/v0.6.0...v0.7.0) (2026-09-13)


### Features

* add cleanup risk profiles ([#124](https://github.com/svg153/reclaimit/issues/124)) ([0894153](https://github.com/svg153/reclaimit/commit/089415306a3487a4eb0b6a229f1b986a249336f7))

## [0.6.0](https://github.com/svg153/reclaimit/compare/v0.5.0...v0.6.0) (2026-09-13)


### Features

* explain cleanup candidate safety ([#122](https://github.com/svg153/reclaimit/issues/122)) ([9427a82](https://github.com/svg153/reclaimit/commit/9427a82ae46175cbafb8172eac91932b8ed6e30a))

## [0.5.0](https://github.com/svg153/reclaimit/compare/v0.4.2...v0.5.0) (2026-09-13)


### Features

* add doctor command ([#120](https://github.com/svg153/reclaimit/issues/120)) ([86e1b64](https://github.com/svg153/reclaimit/commit/86e1b64e4f2bca47f2aa9e1292187076f1ad857d))

## [0.4.2](https://github.com/svg153/reclaimit/compare/v0.4.1...v0.4.2) (2026-08-21)


### Bug Fixes

* **cli:** register selection manifest flags ([9817515](https://github.com/svg153/reclaimit/commit/98175154ce9f2f964c5c96a413279a3c291bef5c))

## [0.4.1](https://github.com/svg153/reclaimit/compare/v0.4.0...v0.4.1) (2026-08-21)


### Bug Fixes

* **scanner:** keep older-than in AnalyzeOptions ([98fec13](https://github.com/svg153/reclaimit/commit/98fec137f912eb67a0994ed81b99b5415751077a))

## [0.4.0](https://github.com/svg153/reclaimit/compare/v0.3.0...v0.4.0) (2026-08-20)


### Features

* **cli:** add reviewed selection manifests ([a087cfc](https://github.com/svg153/reclaimit/commit/a087cfc825bd3169643c137b06110320cb474109))


### Bug Fixes

* **cli:** import duration parsing dependencies ([0767d4a](https://github.com/svg153/reclaimit/commit/0767d4aa5433fcc762e2db5b4bfa15569789ab05))
* repair selection manifest CI compilation ([5589ef0](https://github.com/svg153/reclaimit/commit/5589ef02a591ed701837cf55cb41cab80a9fa9af))

## [0.3.0](https://github.com/svg153/reclaimit/compare/v0.2.2...v0.3.0) (2026-08-20)


### Features

* **scanner:** filter candidates by age ([1f45282](https://github.com/svg153/reclaimit/commit/1f4528235260ba093695a538e66e67eea2451a8e))

## [0.2.2](https://github.com/svg153/reclaimit/compare/v0.2.1...v0.2.2) (2026-08-19)


### Bug Fixes

* **pages:** remove root symlink from static site source ([4399165](https://github.com/svg153/reclaimit/commit/439916519d3e9cff9436dada9a133da8ef5376f7))

## [0.2.1](https://github.com/svg153/reclaimit/compare/v0.2.0...v0.2.1) (2026-08-19)


### Bug Fixes

* **release:** fetch tags created during release workflow ([7b9683f](https://github.com/svg153/reclaimit/commit/7b9683f52a4804cf2c585fbaf9fb4b1793347f82))
* **release:** publish artifacts only from version tags ([7dd56e7](https://github.com/svg153/reclaimit/commit/7dd56e7e5c2273c93d5a50d43a661d92853775f3))

## [0.2.0](https://github.com/svg153/reclaimit/compare/v0.1.6...v0.2.0) (2026-08-14)


### Features

* add --dry-run to clean + 70+ tests + Gentle-AI setup ([#16](https://github.com/svg153/reclaimit/issues/16)) ([cbbbf21](https://github.com/svg153/reclaimit/commit/cbbbf21a209df9d045ee2dc6f62931944d67ee70))
* add --quiet flag for non-interactive / scripted output ([15212f3](https://github.com/svg153/reclaimit/commit/15212f3771d3595a7a0fdd2e78764762588fef1b)), closes [#25](https://github.com/svg153/reclaimit/issues/25)
* add automated multi-distro release notes generation ([6a47145](https://github.com/svg153/reclaimit/commit/6a471456adaa1e56abcd66c9c79f0c333319fb5a)), closes [#26](https://github.com/svg153/reclaimit/issues/26)
* add Bun package manager cache support ([e954df7](https://github.com/svg153/reclaimit/commit/e954df77dc9a63a3658dd34a38daeb53e1f77022))
* add grouping and summarization features for disk usage analysis ([9e1e15e](https://github.com/svg153/reclaimit/commit/9e1e15e3f93a8f27b26bcfa6aac651719c106b1f))
* add JSON output, .reclaimitignore support, and 12 new categories ([7e1cb86](https://github.com/svg153/reclaimit/commit/7e1cb86ba912a846792f6a7e910b278f7fc4f24b))
* add landing page and comprehensive SEO optimization ([f2074b6](https://github.com/svg153/reclaimit/commit/f2074b602ade80ed15e751cc9d28b5e2946710e7))
* add macOS cleanup candidates support ([d9199bc](https://github.com/svg153/reclaimit/commit/d9199bcb4faed12046537844c3257adbb3c2448c))
* **scanner:** add concurrent traversal and scan limits ([be3f9ca](https://github.com/svg153/reclaimit/commit/be3f9ca1b71a9ee75fe6252679b356b3065ecfbc))
* **scanner:** detect pip and pipx data directories ([55c544a](https://github.com/svg153/reclaimit/commit/55c544a39cda8895b837df9f3829d944e695889b))
* unify gentle-ai Hermes bridge + ecosystem setup (APM) ([#20](https://github.com/svg153/reclaimit/issues/20)) ([8753cab](https://github.com/svg153/reclaimit/commit/8753cab301ae231dbd557275b4dec30a2ba715ba))


### Bug Fixes

* auto-enable GitHub Pages in docs workflow ([a2bcb35](https://github.com/svg153/reclaimit/commit/a2bcb35ae747b524122665a6f571eae36dbff250))
* **clean:** quarantine verified candidates before deletion ([#50](https://github.com/svg153/reclaimit/issues/50)) ([c22ae65](https://github.com/svg153/reclaimit/commit/c22ae654bb6dba6f8a129b9014d0afa244b38fd8))
* **clean:** verify candidates before deletion ([b9cb9ca](https://github.com/svg153/reclaimit/commit/b9cb9ca4f60effbb238aec9226b33eb81e4f1f2f))
* **cli:** reject ambiguous command input ([#57](https://github.com/svg153/reclaimit/issues/57)) ([e0e85ab](https://github.com/svg153/reclaimit/commit/e0e85abb60f1508b929629aed083667caf22a6cd))
* grant CodeQL workflow required permissions ([420dd07](https://github.com/svg153/reclaimit/commit/420dd079b4862a9655b5b1184f5bc5595e51c1a9))
* **release:** publish a true multi-platform container image ([#53](https://github.com/svg153/reclaimit/issues/53)) ([dfe6b65](https://github.com/svg153/reclaimit/commit/dfe6b654ed6c35adb973d22a6715a3b7290bbb73))
* remove conflicting deploy-pages workflow (legacy Pages mode active) ([2d5b599](https://github.com/svg153/reclaimit/commit/2d5b599a38e25141fa2b784fbbe562c0e3d4b4a0))
* **renderer:** neutralize untrusted display values ([481e4b3](https://github.com/svg153/reclaimit/commit/481e4b36a90c9662858f84977eb1e66bd9d32df3)), closes [#64](https://github.com/svg153/reclaimit/issues/64)
* restore repository quality and publish SEO-ready site ([#43](https://github.com/svg153/reclaimit/issues/43)) ([7604a29](https://github.com/svg153/reclaimit/commit/7604a29b78fafc253fd367363a8721801ba40014))
* **scanner:** preserve Bun runtime and global tools ([#61](https://github.com/svg153/reclaimit/issues/61)) ([547833f](https://github.com/svg153/reclaimit/commit/547833f372945c4a447c87238f9dc221b2968210))
* **scanner:** reject unknown category filters ([#60](https://github.com/svg153/reclaimit/issues/60)) ([4f0a736](https://github.com/svg153/reclaimit/commit/4f0a7361f445fa6b9d2c5de202579ae4862d1736))
* **security:** require patched Go toolchains ([#55](https://github.com/svg153/reclaimit/issues/55)) ([08d3fb6](https://github.com/svg153/reclaimit/commit/08d3fb687a83ab02a9e0fab55777bcea3e7c2e22))
* switch docs deployment to official Pages actions ([53f5cc7](https://github.com/svg153/reclaimit/commit/53f5cc7a15780abafb69a098974b2ac58048cc63))
* **tui:** emit a paste-safe selection command ([#59](https://github.com/svg153/reclaimit/issues/59)) ([a3ad1ca](https://github.com/svg153/reclaimit/commit/a3ad1cae63b5befbd19a586d8399ee18ba884371))
* update site URLs to GitHub Pages (svg153.github.io/reclaimit) ([dd68eb6](https://github.com/svg153/reclaimit/commit/dd68eb64045fb214ad0eff4bd77d5d11a3f769d8))
* validate Taskfile and stabilize docs publishing ([e5aac99](https://github.com/svg153/reclaimit/commit/e5aac99e9d089e071a3076e8bc88034a3843cb91))


### Performance Improvements

* **scanner:** enforce a traversal-wide worker ceiling ([#51](https://github.com/svg153/reclaimit/issues/51)) ([eb3d6f1](https://github.com/svg153/reclaimit/commit/eb3d6f19310a3a655419ac1bf6094c72ee1682db))

## [Unreleased]

### Added

- guarded cleanup with pre-delete identity checks, same-filesystem quarantine,
  and recovery paths for changed data
- traversal-wide worker limit, cancellation, depth limits, JSON output, and
  reusable coverage enforcement
- pip, pipx, Bun download-cache, and macOS cleanup categories
- reproducible terminal demo, benchmark methodology, growth baseline, and
  repository security and community health files
- verified release archives, Linux packages, checksums, and multi-platform
  container configuration

### Changed

- release workflows inject version metadata, pin actions by commit, and publish
  true amd64/arm64 container images
- cleanup categories and CLI filters now fail closed on unsafe or unknown input
- README and landing-page copy now use verified developer-cleanup positioning
- repository no longer tracks generated binaries, editor databases, or dead
  placeholder packages

### Fixed

- total scanned bytes no longer depend on the top-N display limit
- unknown commands and positional arguments no longer trigger a default scan
- generated TUI reproduction commands are safe to paste into a POSIX shell
- Bun cleanup preserves the runtime and global tools outside
  `.bun/install/cache`
- GitHub Pages, installer verification, release targets, Windows metrics, race
  handling, and package-level coverage regressions

## [0.1.6] - 2026-05-21

### Added

- multi-platform release artifacts
- improved TUI tree and markdown reporting
- Dependabot, CodeQL and GitHub Pages automation

### Fixed

- cross-platform filesystem usage build issues
- release artifact upload flow
