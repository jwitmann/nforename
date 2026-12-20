# Changelog

<!-- markdownlint-disable MD024 --><!-- repeated bucket headings -->

Generated from commit subjects (`scripts/changelog.sh`).
Single source: each tag's section is also used as the GitHub release notes.

## [v0.1.2] - 2026-12-20

### Features

- add multi-target and multi-root planning ([`64464d4`](https://github.com/jwitmann/nforename/commit/64464d4d407cf383af42467b65fa8a0206d3a98f))

### Fixes

- update setup-go action and disable Go cache in CI ([`b34f3bb`](https://github.com/jwitmann/nforename/commit/b34f3bb28c785249b66dbadf30349df89fef466a))

## [v0.1.1] - 2026-12-19

### Features

- add cores config and parallelize read-only planning ([`b6360d4`](https://github.com/jwitmann/nforename/commit/b6360d46cb03457be69ead43c7fc277130d7c6e9))

## [v0.1.0] - 2026-12-19

### Features

- add NFO and rendering primitives ([`04f5b94`](https://github.com/jwitmann/nforename/commit/04f5b94cbb51f8fc9cc249dd617f60453b7d2f55))
- add media probing and stream cache ([`97cbfcd`](https://github.com/jwitmann/nforename/commit/97cbfcd2a1e8de439bd515d0a1e53cfbb9ac434a))
- add direct media rename workflow ([`952c94b`](https://github.com/jwitmann/nforename/commit/952c94b11eed12cc0e6669af53d5770ef5925da1))
- add batch and folder workflows ([`dde80a6`](https://github.com/jwitmann/nforename/commit/dde80a6dd70ad380d10de1ed355eb91edfee4e28))
- add music video file workflow ([`d3d62da`](https://github.com/jwitmann/nforename/commit/d3d62da0bc406d12fae3f65660bf30c5cd1a435a))
- expose importable planner library ([`30fe604`](https://github.com/jwitmann/nforename/commit/30fe6043754690b9d7a13cc0e4908de77a207f77))
- select categories by NFO kind for arbitrary paths ([`065efb6`](https://github.com/jwitmann/nforename/commit/065efb6f1fe58019d678485ca0f944acec9dc315))
- infer CLI mode from positional path when unambiguous ([`bb2aa16`](https://github.com/jwitmann/nforename/commit/bb2aa160457418ddfb247113e752c10617ad4334))

### Fixes

- accept dotted direct basenames ([`fb78d47`](https://github.com/jwitmann/nforename/commit/fb78d47d7d91091724f088d95a0bad5d7a40b6a6))
- resolve folder alias to final folder name ([`4807a8d`](https://github.com/jwitmann/nforename/commit/4807a8dbfcf273699064aa98b4dc30592c795874))
- reject overflowing template indexes without panic ([`c2f1d48`](https://github.com/jwitmann/nforename/commit/c2f1d483c7c8099b242fa1dfa552d21c103fe91b))
- keep batch title renames inside configured roots ([`02ba8bb`](https://github.com/jwitmann/nforename/commit/02ba8bb3b86f2f4547f8175d56504f33d47d839d))
- derive batch group names from included units ([`a0150a9`](https://github.com/jwitmann/nforename/commit/a0150a94dbec5af73a9565d2a80c91a415a92af6))
- honor explicit false batch operation flags ([`3fc04c9`](https://github.com/jwitmann/nforename/commit/3fc04c955ccf8c3b08f51740219d8ed8d5c6d5a0))
- classify CLI errors by stage and parse help uniformly ([`b890cf6`](https://github.com/jwitmann/nforename/commit/b890cf61662489cf9ac85035d041f544ff98f385))
- isolate missing configured roots in batch scans ([`a69fc9d`](https://github.com/jwitmann/nforename/commit/a69fc9d0cfe9abff04912c2c51e0cfacad91b99c))
- treat invalid sidecar NFOs as errors not skips ([`fb6545e`](https://github.com/jwitmann/nforename/commit/fb6545ea5b00471bd8d706699d5dbd5055f82c62))
- require agreeing numeric seasons per season folder ([`c71dbef`](https://github.com/jwitmann/nforename/commit/c71dbef3c2512f2da03c5c9269560059c9300908))
- probe before batch folder and season rendering ([`1c5afbd`](https://github.com/jwitmann/nforename/commit/1c5afbdb1980cbab7ab41404dd6c490885635d15))
- make legacy audio inert and pin folder alias ([`19e23a2`](https://github.com/jwitmann/nforename/commit/19e23a2553eb9b5ccd6bee943f40681043bc9a11))
- accept tv kind and reject duplicate category kinds ([`ae1cbc0`](https://github.com/jwitmann/nforename/commit/ae1cbc08a4c2b46ac4caac211eb30ab9516d65df))
- harden probe bounds, collision indexes, and plan snapshots ([`14fb1ed`](https://github.com/jwitmann/nforename/commit/14fb1ed7cf8353677282164ca66d90d756f65fde))
- require config existence and expand batch isolation tests ([`2d2c8cf`](https://github.com/jwitmann/nforename/commit/2d2c8cf6b1ac40e0b6b053c21fb0f749a8eaa9f7))
- cap component lengths and honor cancellation in planning ([`0d0a5bf`](https://github.com/jwitmann/nforename/commit/0d0a5bf95c78304abb4af77028743990bfa4ff60))
- decouple operation flags from CLI target mode ([`9ac32de`](https://github.com/jwitmann/nforename/commit/9ac32deb01f21e6d474ff3dd2a5f7e0678e1e34c))

### Performance

- avoid 9p metadata storms in companion and show lookup ([`bdd8b73`](https://github.com/jwitmann/nforename/commit/bdd8b731176066726518e5e8c1613f824df7542a))
- reuse intermediate planning stats with fresh final validation ([`6097aae`](https://github.com/jwitmann/nforename/commit/6097aae12e9d73260fd8ae5bf287980388a61612))
- use cached folder inventory for discovery and NFO association ([`06ceae3`](https://github.com/jwitmann/nforename/commit/06ceae3d3ba3e90ffe9eaaf270a60c3c1fd26bf5))
- dedupe media by file identity and share folder rendering ([`1be8dc0`](https://github.com/jwitmann/nforename/commit/1be8dc055d959c3d5149bf99af1f01de08f70fcc))
- index collision planning checks with maps ([`7115201`](https://github.com/jwitmann/nforename/commit/711520140b000b21a2afc69d93dba53f3f34dfff))
- cache compiled cleaners and parsed templates ([`51a1beb`](https://github.com/jwitmann/nforename/commit/51a1beb5a25746ee92d9d46d008eb425bb22e49f))

### Refactoring

- scope media extensions by category ([`4b912f0`](https://github.com/jwitmann/nforename/commit/4b912f0564d5899e6ca434b933922afa4d55b0df))
- use portable rename apply ([`d8d5ce9`](https://github.com/jwitmann/nforename/commit/d8d5ce9de0cf23b2e0f82ab0eb4ee3db72e98fd5))
- make probe cache planning in-memory only ([`cf21a37`](https://github.com/jwitmann/nforename/commit/cf21a3753adcfa8384518ee531f7fd918062c31b))
- route the CLI through the renametool facade ([`7081886`](https://github.com/jwitmann/nforename/commit/7081886aff72905f8a9251aa90a1921b4f07e313))
- make direct --file a boolean flag with positional path ([`c8406a8`](https://github.com/jwitmann/nforename/commit/c8406a883291064df4dffcb560986c23c558d605))
- centralize streamdetails lookup and path normalization ([`dc02dc6`](https://github.com/jwitmann/nforename/commit/dc02dc6fdefc4bf2686330d05c20a5ffabd6b53d))
- simplify atomic NFO save validation and clones ([`c468f01`](https://github.com/jwitmann/nforename/commit/c468f01dbaec81a9b80cd7fc932f8c2f5fefcb5c))
- retain NFO source digest instead of byte copy ([`21cdeb5`](https://github.com/jwitmann/nforename/commit/21cdeb5b49e109d31f554c6b59e8b4902d628fa0))
- rename project uniformly to nforename ([`b4db3f5`](https://github.com/jwitmann/nforename/commit/b4db3f57fb1e26b9a30ea7b7f41be1d4d967da79))

### Documentation

- remove standalone audio from scope ([`a8b063f`](https://github.com/jwitmann/nforename/commit/a8b063fc331b58e8db3944d313ee3c886374ece3))
- add music video example category ([`610dc8d`](https://github.com/jwitmann/nforename/commit/610dc8d6f8310b1500d583a9a54f59cc4c5853ed))
- include png thumbnail companions in example config ([`a2be5d0`](https://github.com/jwitmann/nforename/commit/a2be5d01821fdd7968e143705834352fd699c60d))
- record design review findings ([`71c6628`](https://github.com/jwitmann/nforename/commit/71c6628bfe2d1d83e8bbced401df430d3e748ab4))
- define renamer target model with kind-based selection ([`4869428`](https://github.com/jwitmann/nforename/commit/4869428918b62bc7c2a79b5c4a91e73594ca200c))
- add user manual and Go library API guide ([`d48f26d`](https://github.com/jwitmann/nforename/commit/d48f26d0308658abd990f7e7b8f6a93e46cfa79a))
- add MIT license and clean up gitignore ([`5b92481`](https://github.com/jwitmann/nforename/commit/5b92481da56fa3962f07ee6230c0a4c223a96b45))

### Other

- bootstrap NFO rename tool ([`03382d0`](https://github.com/jwitmann/nforename/commit/03382d0b4ad017fdc2b3438dfc67300034c7ba2f))
