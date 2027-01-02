# Changelog

## [0.11.7](https://github.com/musher-dev/musher-cli/compare/v0.11.6...v0.11.7) (2027-01-02)


### Features

* **cli:** do what is left of an agent's setup (pelorus 0278) ([#381](https://github.com/musher-dev/musher-cli/issues/381)) ([2457e75](https://github.com/musher-dev/musher-cli/commit/2457e75d48319b27bed9e71fb9460aa49411f81d))

## [0.11.6](https://github.com/musher-dev/musher-cli/compare/v0.11.5...v0.11.6) (2027-01-02)


### Features

* **cli:** report agents you run yourself on OpenClaw or Hermes. One that you already run starts to report to Musher after you upgrade. The report says only that the harness is there, its version and how the machine is, and the agent's sponsor can be mailed when it stops reporting. Start it with `--no-connect` to send nothing. `musher agent link` now reports on the harness that the agent's spec names, also where another one is installed ([6ec5e08](https://github.com/musher-dev/musher-cli/commit/6ec5e0892142e4162af47e00e1e1baec8ddf1235))

## [0.11.5](https://github.com/musher-dev/musher-cli/compare/v0.11.4...v0.11.5) (2027-01-02)


### Bug Fixes

* **cli:** report a broken config file in doctor instead of crashing ([#375](https://github.com/musher-dev/musher-cli/issues/375)) ([980cbfd](https://github.com/musher-dev/musher-cli/commit/980cbfdb13ae898f01e38905d96c113b3ca095f0))

## [0.11.4](https://github.com/musher-dev/musher-cli/compare/v0.11.3...v0.11.4) (2027-01-02)


### Bug Fixes

* **cli:** wait for a program file that is in use when updating on Windows ([#376](https://github.com/musher-dev/musher-cli/issues/376)) ([e1f3071](https://github.com/musher-dev/musher-cli/commit/e1f3071929ef8ff05841166417ba22aa2562c7c7))

## [0.11.3](https://github.com/musher-dev/musher-cli/compare/v0.11.2...v0.11.3) (2027-01-02)


### Features

* **cli:** create desks and say what they are for ([#372](https://github.com/musher-dev/musher-cli/issues/372)) ([e681298](https://github.com/musher-dev/musher-cli/commit/e6812987050c5ae0c51ba0d97a7909c79caf4415))

## [0.11.2](https://github.com/musher-dev/musher-cli/compare/v0.11.1...v0.11.2) (2027-01-02)


### Features

* **cli:** report how a hosted agent is from the chat bridge ([#371](https://github.com/musher-dev/musher-cli/issues/371)) ([88e9e86](https://github.com/musher-dev/musher-cli/commit/88e9e868c343b858324f90e1802e868cb58eda91))

## [0.11.1](https://github.com/musher-dev/musher-cli/compare/v0.11.0...v0.11.1) (2027-01-02)


### Features

* **cli:** have Musher run an agent you run yourself (pelorus 0281) ([#369](https://github.com/musher-dev/musher-cli/issues/369)) ([1faa1dc](https://github.com/musher-dev/musher-cli/commit/1faa1dc27d9c9ee145ee0280d414ee33a6d9207d))

## [0.11.0](https://github.com/musher-dev/musher-cli/compare/v0.10.2...v0.11.0) (2027-01-02)


### ⚠ BREAKING CHANGES

* **cli:** A service that runs `musher agent run <slug>`, signed in as that agent, beside an old file or folder named `<slug>` no longer starts once that file differs from the spec kept in Musher. It ends with exit code 10. To run the spec in Musher, change the command to `musher agent run <slug> --from-musher`. To keep running the file, change it to `musher agent run ./<slug>`.

### Bug Fixes

* **cli:** refuse an old file named like an agent whose spec is in Musher ([4ab9281](https://github.com/musher-dev/musher-cli/commit/4ab92813f3d8284b5f412ef75c2394130819f935))

## [0.10.2](https://github.com/musher-dev/musher-cli/compare/v0.10.1...v0.10.2) (2027-01-01)


### Features

* **cli:** deploy an agent from its folder (pelorus 0278) ([#352](https://github.com/musher-dev/musher-cli/issues/352)) ([2abff57](https://github.com/musher-dev/musher-cli/commit/2abff57cd88a74a6752a5ce0b39b8485ca7ba557))


### Bug Fixes

* **cli:** call an agent people run themselves self-hosted ([#362](https://github.com/musher-dev/musher-cli/issues/362)) ([a953851](https://github.com/musher-dev/musher-cli/commit/a953851282ea1708e3356a86daa3fb41002a250b))

## [0.10.1](https://github.com/musher-dev/musher-cli/compare/v0.10.0...v0.10.1) (2027-01-01)


### Bug Fixes

* **cli:** name the Console you're signed in to ([#359](https://github.com/musher-dev/musher-cli/issues/359)) ([91c48f2](https://github.com/musher-dev/musher-cli/commit/91c48f201754c6288ed965e4080800e7263ff598))

## [0.10.0](https://github.com/musher-dev/musher-cli/compare/v0.9.17...v0.10.0) (2027-01-01)


### ⚠ BREAKING CHANGES

* **cli:** `musher hosted-agent list`, `get`, `create`, `update`, `stop`, `resume`, `restart` and `delete` are `musher agent …`. The old names fail with exit code 64 and say what to type. `hosted-agent chat-bridge run`, which images start, keeps its name.

### Features

* **cli:** manage every agent with musher agent ([#353](https://github.com/musher-dev/musher-cli/issues/353)) ([68b9454](https://github.com/musher-dev/musher-cli/commit/68b9454973ff33c00e2158d111d5e0497c401a97))

## [0.9.17](https://github.com/musher-dev/musher-cli/compare/v0.9.16...v0.9.17) (2027-01-01)


### Features

* **cli:** let an agent say what it reaches ([#354](https://github.com/musher-dev/musher-cli/issues/354)) ([6ea2c32](https://github.com/musher-dev/musher-cli/commit/6ea2c322917d629fd0e08175637093740830a0c1))

## [0.9.16](https://github.com/musher-dev/musher-cli/compare/v0.9.15...v0.9.16) (2027-01-01)


### Bug Fixes

* **cli:** say how to start an agent whose spec is in Musher ([#349](https://github.com/musher-dev/musher-cli/issues/349)) ([95d4427](https://github.com/musher-dev/musher-cli/commit/95d442797bc80665ff8caf94ad0bc5a79700b22c)), refs [#346](https://github.com/musher-dev/musher-cli/issues/346)

## [0.9.15](https://github.com/musher-dev/musher-cli/compare/v0.9.14...v0.9.15) (2027-01-01)


### Features

* **cli:** create and manage hosted agents ([#347](https://github.com/musher-dev/musher-cli/issues/347)) ([13c582c](https://github.com/musher-dev/musher-cli/commit/13c582c1b610916bd5b70e1ec435687ae7f6f97d))

## [0.9.14](https://github.com/musher-dev/musher-cli/compare/v0.9.13...v0.9.14) (2027-01-01)


### Features

* **cli:** sign an agent in when it is started by its slug ([#344](https://github.com/musher-dev/musher-cli/issues/344)) ([196e2e6](https://github.com/musher-dev/musher-cli/commit/196e2e61889ae4e9356cea4d15c8b2e7b444ec63))

## [0.9.13](https://github.com/musher-dev/musher-cli/compare/v0.9.12...v0.9.13) (2027-01-01)


### Bug Fixes

* **config:** read a setting that stands twice in a file the same way each time, the one with dots before the group ([2d39ec8](https://github.com/musher-dev/musher-cli/commit/2d39ec80ad1adc740fa83b769af0d725cd686e76))
* **config:** warn when config.yaml is a folder ([2d39ec8](https://github.com/musher-dev/musher-cli/commit/2d39ec80ad1adc740fa83b769af0d725cd686e76))


### Performance Improvements

* **config:** make the program about 0.8 MB smaller, without viper ([2d39ec8](https://github.com/musher-dev/musher-cli/commit/2d39ec80ad1adc740fa83b769af0d725cd686e76))

## [0.9.12](https://github.com/musher-dev/musher-cli/compare/v0.9.11...v0.9.12) (2027-01-01)


### Bug Fixes

* **auth:** name the page your sign-in and keys are on now ([f875da7](https://github.com/musher-dev/musher-cli/commit/f875da7ab12b1e57c50178a6a748fa7440b931f3))
* **cli:** name the page your sign-in and keys are on now ([#326](https://github.com/musher-dev/musher-cli/issues/326)) ([f875da7](https://github.com/musher-dev/musher-cli/commit/f875da7ab12b1e57c50178a6a748fa7440b931f3))

## [0.9.11](https://github.com/musher-dev/musher-cli/compare/v0.9.10...v0.9.11) (2027-01-01)


### Bug Fixes

* **config:** write a setting to the file that is read ([#338](https://github.com/musher-dev/musher-cli/issues/338)) ([83c9e4e](https://github.com/musher-dev/musher-cli/commit/83c9e4e3e531de799dddbf8d0b9de1b00dda2fdb))

## [0.9.10](https://github.com/musher-dev/musher-cli/compare/v0.9.9...v0.9.10) (2027-01-01)


### Features

* **cli:** list the organization's agents, and show how one is ([#334](https://github.com/musher-dev/musher-cli/issues/334)) ([20f8d94](https://github.com/musher-dev/musher-cli/commit/20f8d94932f4cc6feb654f424d57eb9ff4c08571))

## [0.9.9](https://github.com/musher-dev/musher-cli/compare/v0.9.8...v0.9.9) (2027-01-01)


### Features

* **cli:** start an agent from the spec that Musher keeps ([#330](https://github.com/musher-dev/musher-cli/issues/330)) ([cce7d28](https://github.com/musher-dev/musher-cli/commit/cce7d28c69b53e9595f548fd5780b61aaffbeca0))

## [0.9.8](https://github.com/musher-dev/musher-cli/compare/v0.9.7...v0.9.8) (2027-01-01)


### Features

* **cli:** start an agent on Hermes, and tell its chat the charter ([#328](https://github.com/musher-dev/musher-cli/issues/328)) ([cf75d75](https://github.com/musher-dev/musher-cli/commit/cf75d754edb13760ff39a8a11d8da156e84e4ba1)), refs [#294](https://github.com/musher-dev/musher-cli/issues/294)

## [0.9.7](https://github.com/musher-dev/musher-cli/compare/v0.9.6...v0.9.7) (2027-01-01)


### Features

* **cli:** say how much CPU, memory and disk the agent has and uses ([#324](https://github.com/musher-dev/musher-cli/issues/324)) ([a0236e8](https://github.com/musher-dev/musher-cli/commit/a0236e863e563173ba19a5dc56bbb860dfd31359))

## [0.9.6](https://github.com/musher-dev/musher-cli/compare/v0.9.5...v0.9.6) (2026-12-31)


### Features

* **cli:** start a hosted agent with agent run, with or without a spec ([#315](https://github.com/musher-dev/musher-cli/issues/315)) ([b182d33](https://github.com/musher-dev/musher-cli/commit/b182d33919b376857317e0b49522f356e5436cfc))


### Bug Fixes

* **auth:** stop blaming the clock for a refused API key ([#322](https://github.com/musher-dev/musher-cli/issues/322)) ([7776c06](https://github.com/musher-dev/musher-cli/commit/7776c06e01cc92d8985e405ffdff17b65f268665))

## [0.9.5](https://github.com/musher-dev/musher-cli/compare/v0.9.4...v0.9.5) (2026-12-31)


### Features

* **cli:** run an agent on OpenClaw with agent run ([#312](https://github.com/musher-dev/musher-cli/issues/312)) ([ae26b8a](https://github.com/musher-dev/musher-cli/commit/ae26b8a6ed274c86f16e8a1441d418c17a88f5d1))

## [0.9.4](https://github.com/musher-dev/musher-cli/compare/v0.9.3...v0.9.4) (2026-12-31)


### Bug Fixes

* **cli:** say who decides whether an agent acts for its sponsor ([#308](https://github.com/musher-dev/musher-cli/issues/308)) ([41e2922](https://github.com/musher-dev/musher-cli/commit/41e2922625489007fb82da559bbb7ac0bf843249))

## [0.9.3](https://github.com/musher-dev/musher-cli/compare/v0.9.2...v0.9.3) (2026-12-31)


### Features

* **agent:** tell an agent its position or its expertise ([4b62d5e](https://github.com/musher-dev/musher-cli/commit/4b62d5e084904d72c414a0d262e3abe33583a5d4))
* **harness:** tell an agent its position or its expertise ([#309](https://github.com/musher-dev/musher-cli/issues/309)) ([4b62d5e](https://github.com/musher-dev/musher-cli/commit/4b62d5e084904d72c414a0d262e3abe33583a5d4))

## [0.9.2](https://github.com/musher-dev/musher-cli/compare/v0.9.1...v0.9.2) (2026-12-31)


### Features

* **harness:** let members chat with an OpenCode agent ([#306](https://github.com/musher-dev/musher-cli/issues/306)) ([0382199](https://github.com/musher-dev/musher-cli/commit/0382199538a022b0429f8ce550531964058bd561))
* **hosted-agent:** let members chat with an OpenCode agent ([0382199](https://github.com/musher-dev/musher-cli/commit/0382199538a022b0429f8ce550531964058bd561))

## [0.9.1](https://github.com/musher-dev/musher-cli/compare/v0.9.0...v0.9.1) (2026-12-30)


### Bug Fixes

* **validate:** check documents by the specifications pack 2.20.0 ([#304](https://github.com/musher-dev/musher-cli/issues/304)) ([dca5e7d](https://github.com/musher-dev/musher-cli/commit/dca5e7d56dcb4ff22ddfb00a3c20db60fc10bf68))

## [0.9.0](https://github.com/musher-dev/musher-cli/compare/v0.8.24...v0.9.0) (2026-12-30)


### ⚠ BREAKING CHANGES

* **cli:** `musher work` is gone, with no alias. Use `musher desk work list --local` for `musher work list`, and `musher desk work get <ref> --local` for `musher work get <ref>`. The flags are the same. With --json, a list has one record for each item in `data`, which names its `desk`, and no longer one entry for each desk with its `items`. An item is the whole answer of `get`, and no longer under `item`.

### Features

* **cli:** remove musher work, which desk work replaces ([#299](https://github.com/musher-dev/musher-cli/issues/299)) ([becb085](https://github.com/musher-dev/musher-cli/commit/becb0852e8052ac8d0a25ede734aaea224189ba3)), refs [#270](https://github.com/musher-dev/musher-cli/issues/270)


### Bug Fixes

* **cli:** give every session that waits for the worklist a turn ([#301](https://github.com/musher-dev/musher-cli/issues/301)) ([4f7d852](https://github.com/musher-dev/musher-cli/commit/4f7d8522785adfd4e0958b2781deaac62a037147)), refs [#180](https://github.com/musher-dev/musher-cli/issues/180) [#262](https://github.com/musher-dev/musher-cli/issues/262)

## [0.8.24](https://github.com/musher-dev/musher-cli/compare/v0.8.23...v0.8.24) (2026-12-30)


### Features

* **cli:** go on when an agent's spec is kept in Musher ([#292](https://github.com/musher-dev/musher-cli/issues/292)) ([1e106e5](https://github.com/musher-dev/musher-cli/commit/1e106e53da2f0d6b52035faa82c3070cfa4471a2)), refs [#291](https://github.com/musher-dev/musher-cli/issues/291)

## [0.8.23](https://github.com/musher-dev/musher-cli/compare/v0.8.22...v0.8.23) (2026-12-30)


### Features

* **cli:** send health reports of agents on Codex ([#289](https://github.com/musher-dev/musher-cli/issues/289)) ([737c31c](https://github.com/musher-dev/musher-cli/commit/737c31c7b7b22a8693e938f5e529637a21181432)), refs [#195](https://github.com/musher-dev/musher-cli/issues/195)


### Bug Fixes

* **cli:** change the worklist file only once Musher agreed ([#287](https://github.com/musher-dev/musher-cli/issues/287)) ([b673f00](https://github.com/musher-dev/musher-cli/commit/b673f00a0c6e0a39314d1e8d5e2c227e0114f179)), refs [#281](https://github.com/musher-dev/musher-cli/issues/281)
* **update:** close three gaps around a chosen version ([#288](https://github.com/musher-dev/musher-cli/issues/288)) ([a774971](https://github.com/musher-dev/musher-cli/commit/a7749710e7f74b159382affc968ea9c996bccf94)), refs [#283](https://github.com/musher-dev/musher-cli/issues/283)

## [0.8.22](https://github.com/musher-dev/musher-cli/compare/v0.8.21...v0.8.22) (2026-12-30)


### Features

* **cli:** send an agent's spec to Musher ([#285](https://github.com/musher-dev/musher-cli/issues/285)) ([0e7a84f](https://github.com/musher-dev/musher-cli/commit/0e7a84f4e3c4c355b4ae5e83f472c04391da83ad)), refs [#194](https://github.com/musher-dev/musher-cli/issues/194)

## [0.8.21](https://github.com/musher-dev/musher-cli/compare/v0.8.20...v0.8.21) (2026-12-29)


### Bug Fixes

* **update:** keep a version that was installed by name ([#282](https://github.com/musher-dev/musher-cli/issues/282)) ([8bcb816](https://github.com/musher-dev/musher-cli/commit/8bcb8166ab850fbfdb2434d3ae61ac4c5dc1a8d3)), refs [#272](https://github.com/musher-dev/musher-cli/issues/272)

## [0.8.20](https://github.com/musher-dev/musher-cli/compare/v0.8.19...v0.8.20) (2026-12-29)


### Features

* **cli:** tell an agent the desk it staffs on Musher ([#278](https://github.com/musher-dev/musher-cli/issues/278)) ([6a121f3](https://github.com/musher-dev/musher-cli/commit/6a121f389c2e4e70a4b14f145f699d3db75d6150)), refs [#264](https://github.com/musher-dev/musher-cli/issues/264)

## [0.8.19](https://github.com/musher-dev/musher-cli/compare/v0.8.18...v0.8.19) (2026-12-29)


### Features

* **cli:** read this machine's worklist with desk work list --local ([#277](https://github.com/musher-dev/musher-cli/issues/277)) ([f1994fc](https://github.com/musher-dev/musher-cli/commit/f1994fc6b6f44a8525f1a87dee43fcda0c30dabe)), refs [#269](https://github.com/musher-dev/musher-cli/issues/269)

## [0.8.18](https://github.com/musher-dev/musher-cli/compare/v0.8.17...v0.8.18) (2026-12-29)


### Features

* **cli:** run an agent on Codex with agent run ([#275](https://github.com/musher-dev/musher-cli/issues/275)) ([d38e5c8](https://github.com/musher-dev/musher-cli/commit/d38e5c8a419915cfd065857746a29607fcadaf29))
* **cli:** run an agent on Codex, and read how it is ([d38e5c8](https://github.com/musher-dev/musher-cli/commit/d38e5c8a419915cfd065857746a29607fcadaf29))

## [0.8.17](https://github.com/musher-dev/musher-cli/compare/v0.8.16...v0.8.17) (2026-12-29)


### Features

* **cli:** start an agent from its spec with agent run ([#266](https://github.com/musher-dev/musher-cli/issues/266)) ([53130c8](https://github.com/musher-dev/musher-cli/commit/53130c802ef8613347872b53ff22054776c2037e))

## [0.8.16](https://github.com/musher-dev/musher-cli/compare/v0.8.15...v0.8.16) (2026-12-29)


### Features

* **cli:** send a desk's worklist with desk work sync ([#265](https://github.com/musher-dev/musher-cli/issues/265)) ([11b072c](https://github.com/musher-dev/musher-cli/commit/11b072cc84bb160f61540c64eb04db69a928273f))

## [0.8.15](https://github.com/musher-dev/musher-cli/compare/v0.8.14...v0.8.15) (2026-12-29)


### Features

* **cli:** print how an agent would start with agent run --dry-run ([#259](https://github.com/musher-dev/musher-cli/issues/259)) ([2f778a6](https://github.com/musher-dev/musher-cli/commit/2f778a6a5cc54577b99b069c32ea39acd08a30f4))

## [0.8.14](https://github.com/musher-dev/musher-cli/compare/v0.8.13...v0.8.14) (2026-12-29)


### Bug Fixes

* **cli:** refuse control characters in desk work ([#258](https://github.com/musher-dev/musher-cli/issues/258)) ([8a9cc4e](https://github.com/musher-dev/musher-cli/commit/8a9cc4eda5b15cd6b5ec8d3375ad28a7e70c6c59))

## [0.8.13](https://github.com/musher-dev/musher-cli/compare/v0.8.12...v0.8.13) (2026-12-29)


### Bug Fixes

* **chatbridge:** end the first turn after a restart as it ended ([10a0f93](https://github.com/musher-dev/musher-cli/commit/10a0f934e1d68761146671e434bfa99259a3b76f))
* **run:** end the first chat turn after a restart as it ended ([#255](https://github.com/musher-dev/musher-cli/issues/255)) ([10a0f93](https://github.com/musher-dev/musher-cli/commit/10a0f934e1d68761146671e434bfa99259a3b76f))

## [0.8.12](https://github.com/musher-dev/musher-cli/compare/v0.8.11...v0.8.12) (2026-12-28)


### Features

* **validate:** accept whom an agent asks to act as ([#253](https://github.com/musher-dev/musher-cli/issues/253)) ([d1a6a8a](https://github.com/musher-dev/musher-cli/commit/d1a6a8ae1bb76c9e8839bfa5c464d07da48fb540))


### Bug Fixes

* **cli:** sign an agent in with a name and title of up to 200 characters ([#251](https://github.com/musher-dev/musher-cli/issues/251)) ([b15bc1e](https://github.com/musher-dev/musher-cli/commit/b15bc1e29f568371516d5454d1e90b542b303df0))

## [0.8.11](https://github.com/musher-dev/musher-cli/compare/v0.8.10...v0.8.11) (2026-12-28)


### Features

* **cli:** keep in the worklist what a later sync needs ([#249](https://github.com/musher-dev/musher-cli/issues/249)) ([0bcadb9](https://github.com/musher-dev/musher-cli/commit/0bcadb95ff12c8430b12b9372667d95bd2269d45))

## [0.8.10](https://github.com/musher-dev/musher-cli/compare/v0.8.9...v0.8.10) (2026-12-28)


### Features

* **cli:** let the chat bridge drive OpenClaw ([#247](https://github.com/musher-dev/musher-cli/issues/247)) ([d4ec5a3](https://github.com/musher-dev/musher-cli/commit/d4ec5a3d5f440603cd5292ce9a9bb0347e4291a7))

## [0.8.9](https://github.com/musher-dev/musher-cli/compare/v0.8.8...v0.8.9) (2026-12-28)


### Features

* **cli:** add the chat bridge of hosted agents, for Hermes ([#244](https://github.com/musher-dev/musher-cli/issues/244)) ([15cd06b](https://github.com/musher-dev/musher-cli/commit/15cd06b56afe4dc0a8f54504619099abe60a1b40))

## [0.8.8](https://github.com/musher-dev/musher-cli/compare/v0.8.7...v0.8.8) (2026-12-28)


### Features

* **cli:** add a slim edition for images in which agents work ([#242](https://github.com/musher-dev/musher-cli/issues/242)) ([13cee16](https://github.com/musher-dev/musher-cli/commit/13cee16e82810c59a1b2dbaada645565602507f2))

## [0.8.7](https://github.com/musher-dev/musher-cli/compare/v0.8.6...v0.8.7) (2026-12-28)


### Bug Fixes

* **runner:** judge a refusal that cannot be read by its status ([#232](https://github.com/musher-dev/musher-cli/issues/232)) ([1ac3db9](https://github.com/musher-dev/musher-cli/commit/1ac3db93131cef7e3da2d98c3ba9cacc3ef1e79e))

## [0.8.6](https://github.com/musher-dev/musher-cli/compare/v0.8.5...v0.8.6) (2026-12-28)


### Bug Fixes

* **auth:** wait for a renewal before saying that nobody is signed in ([#233](https://github.com/musher-dev/musher-cli/issues/233)) ([7edf332](https://github.com/musher-dev/musher-cli/commit/7edf332433a1636f66545080164ad3dfcc2d2b5f))

## [0.8.5](https://github.com/musher-dev/musher-cli/compare/v0.8.4...v0.8.5) (2026-12-28)


### Bug Fixes

* **cli:** keep secrets out of the project that init converts ([#229](https://github.com/musher-dev/musher-cli/issues/229)) ([48411f0](https://github.com/musher-dev/musher-cli/commit/48411f077708a01b1635e688eb6dc04f844bf01a))

## [0.8.4](https://github.com/musher-dev/musher-cli/compare/v0.8.3...v0.8.4) (2026-12-28)


### Bug Fixes

* **client:** never try again before the server's Retry-After ([#226](https://github.com/musher-dev/musher-cli/issues/226)) ([3b89b9d](https://github.com/musher-dev/musher-cli/commit/3b89b9de91ea34cfaf653b68f9cd1ee0719c1523))

## [0.8.3](https://github.com/musher-dev/musher-cli/compare/v0.8.2...v0.8.3) (2026-12-28)


### Bug Fixes

* **update:** pick only the full edition's archive ([#215](https://github.com/musher-dev/musher-cli/issues/215)) ([8d11296](https://github.com/musher-dev/musher-cli/commit/8d11296057f4836f52509148e2d24f7a354b363a))

## [0.8.2](https://github.com/musher-dev/musher-cli/compare/v0.8.1...v0.8.2) (2026-12-28)


### Features

* **contracts:** publish help, exit codes and settings with the commands ([#209](https://github.com/musher-dev/musher-cli/issues/209)) ([a30c585](https://github.com/musher-dev/musher-cli/commit/a30c5854063050f9570a1ad9d0662ce41f62d6ff))

## [0.8.1](https://github.com/musher-dev/musher-cli/compare/v0.8.0...v0.8.1) (2026-12-28)


### Bug Fixes

* **update:** install a chosen version and update in the background ([#206](https://github.com/musher-dev/musher-cli/issues/206)) ([e8e0d36](https://github.com/musher-dev/musher-cli/commit/e8e0d36582e550e9383f4496448657202659528a))

## [0.8.0](https://github.com/musher-dev/musher-cli/compare/v0.7.6...v0.8.0) (2026-12-28)


### ⚠ BREAKING CHANGES

* **cli:** the links of `musher desk work` have to be https. On a platform with worklists, work that somebody else or nobody holds cannot be ended, and work with an open check cannot end as done.

### Features

* **cli:** keep a desk's work on the platform's worklist ([#204](https://github.com/musher-dev/musher-cli/issues/204)) ([ce516ba](https://github.com/musher-dev/musher-cli/commit/ce516ba76bc1e0802ebad0a87aef220263dd12b5))

## [0.7.6](https://github.com/musher-dev/musher-cli/compare/v0.7.5...v0.7.6) (2026-12-27)


### Features

* **cli:** link an agent from a remote terminal, and say what happened ([#201](https://github.com/musher-dev/musher-cli/issues/201)) ([5d55d48](https://github.com/musher-dev/musher-cli/commit/5d55d484647a5962797143f758bf686642c2faa6))

## [0.7.5](https://github.com/musher-dev/musher-cli/compare/v0.7.4...v0.7.5) (2026-12-27)


### Bug Fixes

* **cli:** say when agents are not turned on for the organization ([#198](https://github.com/musher-dev/musher-cli/issues/198)) ([b5b6fad](https://github.com/musher-dev/musher-cli/commit/b5b6fad91fcd860e3b345c729d89304b54e75048))

## [0.7.4](https://github.com/musher-dev/musher-cli/compare/v0.7.3...v0.7.4) (2026-12-27)


### Features

* **cli:** link the agent in this folder with one command ([#196](https://github.com/musher-dev/musher-cli/issues/196)) ([5fc8f6f](https://github.com/musher-dev/musher-cli/commit/5fc8f6f92e580297d47b119061082a40aa60a504)), refs [#194](https://github.com/musher-dev/musher-cli/issues/194)

## [0.7.3](https://github.com/musher-dev/musher-cli/compare/v0.7.2...v0.7.3) (2026-12-27)


### Features

* **cli:** let an agent sign in as itself ([#192](https://github.com/musher-dev/musher-cli/issues/192)) ([4235d5c](https://github.com/musher-dev/musher-cli/commit/4235d5c250a63048a31ae54dc832f8c26869e6a2))

## [0.7.2](https://github.com/musher-dev/musher-cli/compare/v0.7.1...v0.7.2) (2026-12-27)


### Bug Fixes

* **cli:** name the desk's limit and give a block's note in worklist answers ([#190](https://github.com/musher-dev/musher-cli/issues/190)) ([5a4ca66](https://github.com/musher-dev/musher-cli/commit/5a4ca662d1c924955cabf788391b418989ebec17))

## [0.7.1](https://github.com/musher-dev/musher-cli/compare/v0.7.0...v0.7.1) (2026-12-27)


### Features

* **cli:** report how an agent on this machine is ([#187](https://github.com/musher-dev/musher-cli/issues/187)) ([75eee6a](https://github.com/musher-dev/musher-cli/commit/75eee6a99eb3cd8186be9678a7706377cad7e1c4))

## [0.7.0](https://github.com/musher-dev/musher-cli/compare/v0.6.0...v0.7.0) (2026-12-26)


### ⚠ BREAKING CHANGES

* **cli:** `musher list`, `musher ls` and `musher config profile active` are gone, with no alias. They exit 64 and name the command to use.
* **cli:** `musher list`, `musher ls` and `musher config profile active` are gone, with no alias. They exit 64 and name the command to use.
* **cli:** `musher list`, `musher ls` and `musher config profile active` are gone, with no alias. They exit 64 and name the command to use.

### Features

* **cli:** configure deployments from the terminal ([#170](https://github.com/musher-dev/musher-cli/issues/170)) ([626e614](https://github.com/musher-dev/musher-cli/commit/626e614f4ee86727cc91c0122996f01c6d281cfd))
* **cli:** find, publish and deploy blueprints from the terminal ([#172](https://github.com/musher-dev/musher-cli/issues/172)) ([b19d607](https://github.com/musher-dev/musher-cli/commit/b19d6079e8fbf061c9908ada79d457ab3045561b))
* **cli:** let agents keep a local worklist over MCP ([#182](https://github.com/musher-dev/musher-cli/issues/182)) ([d0145a2](https://github.com/musher-dev/musher-cli/commit/d0145a2e610c99592a4f4d118aa7a4f7c90615da))
* **cli:** put reopened urgent work first and keep a source's title ([#185](https://github.com/musher-dev/musher-cli/issues/185)) ([b8e482a](https://github.com/musher-dev/musher-cli/commit/b8e482a8ae6a24ffe839236ace523d27536f0c46))
* **cli:** run a deployment from the terminal ([#169](https://github.com/musher-dev/musher-cli/issues/169)) ([6b0ccd4](https://github.com/musher-dev/musher-cli/commit/6b0ccd41e6b77c969f8e8155ea337e8d73c4f2e2))
* **cli:** say what a desk's work is done through ([#177](https://github.com/musher-dev/musher-cli/issues/177)) ([7bdd98c](https://github.com/musher-dev/musher-cli/commit/7bdd98c069fa9e8b546475c80b3dca1428fd7146))


### Bug Fixes

* **cli:** show a deployment's real health, readiness and address ([#174](https://github.com/musher-dev/musher-cli/issues/174)) ([05c3a4b](https://github.com/musher-dev/musher-cli/commit/05c3a4b044100115e693643a60e21132fbd9b500))
* **cli:** show what staff do in each tool of a desk ([#178](https://github.com/musher-dev/musher-cli/issues/178)) ([698650b](https://github.com/musher-dev/musher-cli/commit/698650b698dc8f3c29d2b9ef4a79a2cc478c0940)), refs [#176](https://github.com/musher-dev/musher-cli/issues/176)

## [0.6.0](https://github.com/musher-dev/musher-cli/compare/v0.5.0...v0.6.0) (2026-12-24)


### ⚠ BREAKING CHANGES

* **cli:** `musher list`, `musher ls` and `musher config profile active` are gone, with no alias. They exit 64 and name the command to use.
* **cli:** `musher list`, `musher ls` and `musher config profile active` are gone, with no alias. They exit 64 and name the command to use.

### Features

* **cli:** name commands as a noun and then a verb ([#167](https://github.com/musher-dev/musher-cli/issues/167)) ([5a26bdc](https://github.com/musher-dev/musher-cli/commit/5a26bdc603c29015e0d5e7603d9af556074ae32e))
* **cli:** share one set of handlers and one behaviour across commands ([#168](https://github.com/musher-dev/musher-cli/issues/168)) ([5ba7efc](https://github.com/musher-dev/musher-cli/commit/5ba7efc3317a5c33f6c2d8e1538c41c4fb21ffc3))
* **cli:** staff a desk and record the work done there ([#163](https://github.com/musher-dev/musher-cli/issues/163)) ([58f8d59](https://github.com/musher-dev/musher-cli/commit/58f8d591c6c4855ec1ab6289cc9534e4dfc75f75))
* **deploy:** deploy an app from the catalog ([#165](https://github.com/musher-dev/musher-cli/issues/165)) ([b181f1b](https://github.com/musher-dev/musher-cli/commit/b181f1b401d43510fa7c1d6fe277392345794cd4))

## [0.5.0](https://github.com/musher-dev/musher-cli/compare/v0.4.4...v0.5.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **auth:** `musher auth login` with nothing else signs in with the browser instead of asking for an API key, and `--web` means the browser. Use `--api-key -` to type or pipe a key, and `--password` for email and password.
* **cli:** `musher deploy`, `build`, `status` and `logs` refuse a musher.yaml, and `--file` is gone from `deploy` and `build`. Run `musher init` in the directory of the musher.yaml. It writes a .musher/ project that updates the same app, and lists what you now pass as flags, such as --environment and --replicas. Check it with `musher validate`, then delete the musher.yaml.

### Features

* **auth:** sign in with the browser, or paste the code it shows ([#159](https://github.com/musher-dev/musher-cli/issues/159)) ([316225c](https://github.com/musher-dev/musher-cli/commit/316225c06d4e4bf7a2d7c02f159672baecb74526))
* **cli:** init writes a .musher/ project and retires musher.yaml ([#156](https://github.com/musher-dev/musher-cli/issues/156)) ([004b5ff](https://github.com/musher-dev/musher-cli/commit/004b5ff1c8c602a4340fe26c754a159dc50fa8cb))
* **deploy:** deploy, build and status read a .musher/ project ([#154](https://github.com/musher-dev/musher-cli/issues/154)) ([39a7cb8](https://github.com/musher-dev/musher-cli/commit/39a7cb8a89e4eee93a82fb3b86951ce9c94a4d31))
* **validate:** check a project's documents with musher validate ([#151](https://github.com/musher-dev/musher-cli/issues/151)) ([2e5cc0c](https://github.com/musher-dev/musher-cli/commit/2e5cc0cd5bc50d27310066b1b7c7923fcbb5432e))
* **validate:** decide every rule of a document before it is published ([#158](https://github.com/musher-dev/musher-cli/issues/158)) ([678c94d](https://github.com/musher-dev/musher-cli/commit/678c94d44229f79d8d674e71e1cd0b1618b5a4ce))


### Bug Fixes

* **cli:** check every project below a directory ([#157](https://github.com/musher-dev/musher-cli/issues/157)) ([b6e7cc7](https://github.com/musher-dev/musher-cli/commit/b6e7cc7e8eb5a9d25dc4de09dab4354d94bf04dc))
* **client:** read environments, replicas and logs as the API sends them ([#161](https://github.com/musher-dev/musher-cli/issues/161)) ([7f77b4f](https://github.com/musher-dev/musher-cli/commit/7f77b4f69f0ddf790c350f54998c049126b09abd))
* **client:** read environments, replicas and logs as the platform sends them ([7f77b4f](https://github.com/musher-dev/musher-cli/commit/7f77b4f69f0ddf790c350f54998c049126b09abd))
* **safeio:** never delete a file while replacing it ([#155](https://github.com/musher-dev/musher-cli/issues/155)) ([9fd4a75](https://github.com/musher-dev/musher-cli/commit/9fd4a75e16209b2b32c3b38303009fc107ec2dff))

## [0.4.4](https://github.com/musher-dev/musher-cli/compare/v0.4.3...v0.4.4) (2026-12-17)


### Bug Fixes

* **client:** send refreshToken when refreshing a session ([#145](https://github.com/musher-dev/musher-cli/issues/145)) ([bba7e23](https://github.com/musher-dev/musher-cli/commit/bba7e239bef7cccb00c4ffb8573aebd694fc1bed)), closes [#143](https://github.com/musher-dev/musher-cli/issues/143) [#144](https://github.com/musher-dev/musher-cli/issues/144)

## [0.4.3](https://github.com/musher-dev/musher-cli/compare/v0.4.2...v0.4.3) (2026-12-14)


### Features

* **contracts:** publish the command list in a contracts bundle per release ([#139](https://github.com/musher-dev/musher-cli/issues/139)) ([e14ea2b](https://github.com/musher-dev/musher-cli/commit/e14ea2bb06adaecc1413ef3b90a9a649d0d0c53c))


### Bug Fixes

* **auth:** point login help at Settings › API keys ([#137](https://github.com/musher-dev/musher-cli/issues/137)) ([1a42cac](https://github.com/musher-dev/musher-cli/commit/1a42cace81ff45291f5b402863b559a2e39b90fb))
* **deps:** move to Go 1.26.12 and golang.org/x/net 0.64.0 for govulncheck ([#140](https://github.com/musher-dev/musher-cli/issues/140)) ([7f67216](https://github.com/musher-dev/musher-cli/commit/7f67216bc704202ae04f9c09d0e708f93eea086d))

## [0.4.2](https://github.com/musher-dev/musher-cli/compare/v0.4.1...v0.4.2) (2026-12-10)


### Bug Fixes

* **auth:** point login help at the console's API keys page ([#130](https://github.com/musher-dev/musher-cli/issues/130)) ([7b093df](https://github.com/musher-dev/musher-cli/commit/7b093df12f99ff53f643664eaa192afd19b1ce85))

## [0.4.1](https://github.com/musher-dev/musher-cli/compare/v0.4.0...v0.4.1) (2026-11-18)


### Bug Fixes

* **build:** re-exchange a token zot refuses without a challenge ([53e8547](https://github.com/musher-dev/musher-cli/commit/53e85476be844955e8c0b7f95e06d4f01d5bfe94))
* **build:** re-exchange a token zot refuses without a challenge ([40b8844](https://github.com/musher-dev/musher-cli/commit/40b8844639bc81f75bcc72e47afc4be739afc3eb))
* **cli:** read deployment activity in the platform's real shape ([#126](https://github.com/musher-dev/musher-cli/issues/126)) ([67f298a](https://github.com/musher-dev/musher-cli/commit/67f298a84862e31482cd0c1e2e2fde3338575346))
* **cli:** settle deploy and status on the derived deployment status ([#125](https://github.com/musher-dev/musher-cli/issues/125)) ([e4524ab](https://github.com/musher-dev/musher-cli/commit/e4524abd7774772ba896d97ee38033d96fff27f4))

## [0.4.0](https://github.com/musher-dev/musher-cli/compare/v0.3.14...v0.4.0) (2026-11-16)


### ⚠ BREAKING CHANGES

* **deploy:** spec.workload.kind CRON is rejected (use JOB with schedule.cron), and deploy requires a server that serves the v2 component/blueprint routes.
* all bundle and hub commands are removed, along with the cache, search, load, run, and history commands. `musher auth status` no longer reports publisher namespaces; it reports the credential's organization. The oci.registry_url and harness.scrollback_lines config keys are retired. Exit code 7 (ExitHarness) is retired and will not be reassigned.

### Features

* add musher init and musher build; deploy builds from a recipe ([294498a](https://github.com/musher-dev/musher-cli/commit/294498a88601e1408e6a5bd87f5c0fd7958ed129))
* build repos with BuildKit/buildpacks, deploy on the v2 contract, and restore the TUI ([00d4c51](https://github.com/musher-dev/musher-cli/commit/00d4c51f7591ef16de6ed5e53e86d9ee874760c6))
* **build:** build buildpacks on a standalone BuildKit and push with handed credentials ([2b24837](https://github.com/musher-dev/musher-cli/commit/2b248378258ef900dad52fab5875d414386ef5a1))
* **build:** embedded BuildKit and buildpacks engine ([be0deae](https://github.com/musher-dev/musher-cli/commit/be0deae03aa65f783ea75607dc91881aab48adca))
* **deploy:** add the deployment golden path, transport core, and SSE client ([328d9bd](https://github.com/musher-dev/musher-cli/commit/328d9bd4ca871bdb5b82d5b701190929c449bbb6))
* rebuild as a deployment CLI, remove the bundle/hub surface ([94ae1cf](https://github.com/musher-dev/musher-cli/commit/94ae1cffab4c0468eaa9f9c493e447b48c4fc5de))
* **runner:** add runner mode for isolation guest builds ([fc28057](https://github.com/musher-dev/musher-cli/commit/fc28057a825c07a2bcbd5e9f6b0a6e9e31d9afa1))
* **runner:** add runner mode: fetch-source, build and self-test ([19f9a5b](https://github.com/musher-dev/musher-cli/commit/19f9a5b8951a0ea6754b03409f474f2441902c33))
* **runner:** emit the self-test document host-agent's canary parses ([af0d93d](https://github.com/musher-dev/musher-cli/commit/af0d93d462adc40ad5a4667e0cc1c8bd6f725ca5))
* **tui:** deployments, logs, build, deploy and init screens ([74c9710](https://github.com/musher-dev/musher-cli/commit/74c9710fdcf48e67ebc947e1e7c38d57d75d28f1))
* **tui:** reopen the TUI on bare musher ([e9c54ab](https://github.com/musher-dev/musher-cli/commit/e9c54ab97e2c794440867aff6aeea10e74e4e2db))


### Bug Fixes

* **build:** give guest builds a private DOCKER_CONFIG on scratch ([7ea9359](https://github.com/musher-dev/musher-cli/commit/7ea9359a52aea47914d2a824610dd390bca40382))
* **build:** read BuildKit's pushed digest with the grant only ([f00f2b3](https://github.com/musher-dev/musher-cli/commit/f00f2b34c681132a1c540c39e576069299d8202e))
* **build:** renew the push grant during a buildpacks layout push ([ce4177b](https://github.com/musher-dev/musher-cli/commit/ce4177b4ddc33f85afc5f1ea17c3a03df8f96f3c))
* **deploy:** speak the v2 component/blueprint/deployment contract ([9ac7f35](https://github.com/musher-dev/musher-cli/commit/9ac7f3569415cf20d3125f0b7f0d2ee5e5781a63))
* **deps:** bump Go to 1.26.10 and patch vulnerable modules ([c070e9d](https://github.com/musher-dev/musher-cli/commit/c070e9dc004dce57b35653728cc07e26f8cab89c))
* **devcontainer:** enforce LF line endings and run CRLF guard sequentially ([46ae947](https://github.com/musher-dev/musher-cli/commit/46ae947e25d0faed55677e829b3d88025b1247d6))
* **devcontainer:** enforce LF via .gitattributes and run CRLF guard sequentially ([ba3b0a7](https://github.com/musher-dev/musher-cli/commit/ba3b0a72c35a8f760a860bf2ebcabf8d3adfce7d))
* **devcontainer:** keep .claude.json on the Claude config volume ([c640663](https://github.com/musher-dev/musher-cli/commit/c640663f1fa20da995e546386489cdc2fe85a66a))
* **devcontainer:** keep .claude.json on the Claude config volume ([79731d9](https://github.com/musher-dev/musher-cli/commit/79731d99384ee525de11ee2cc27544465afaf928))
* **runner:** make the self-test's registry token exchange ([a6fa186](https://github.com/musher-dev/musher-cli/commit/a6fa186438e8535a8c9c67826442c94a8d92bf07))
* **runner:** never cancel a log batch in flight ([31c46b9](https://github.com/musher-dev/musher-cli/commit/31c46b96f5ad69fd3cd5a964388e52ad6e3ada27))
* **test:** skip the Unix-only permission assertion on Windows ([3d6d29c](https://github.com/musher-dev/musher-cli/commit/3d6d29c1f1df0b4aeaa5d6eba1426b793a5e2a8e))

## [0.3.14](https://github.com/musher-dev/musher-cli/compare/v0.3.13...v0.3.14) (2026-04-09)


### Bug Fixes

* **deps:** bump Go to 1.26.2 to resolve stdlib vulnerabilities ([da5353a](https://github.com/musher-dev/musher-cli/commit/da5353a266b6928b378bbff0e94fab087324d099))


### Performance Improvements

* **hooks:** parallelize pre-push checks and upgrade lefthook to v2 ([d4a1707](https://github.com/musher-dev/musher-cli/commit/d4a1707f0195bd30b81672c08724c514a9b67502))

## [0.3.13](https://github.com/musher-dev/musher-cli/compare/v0.3.12...v0.3.13) (2026-04-07)


### Features

* add workflow package, scrollback config, scroll capture, and agent skills ([2e4c2d4](https://github.com/musher-dev/musher-cli/commit/2e4c2d4754bc928a4b79533b24a8e57beb1b287f))
* centralize config, consolidate packages, harden CI ([16c0801](https://github.com/musher-dev/musher-cli/commit/16c0801a13d4aa1ceccf3cbda5f838c4363729aa))
* centralize config, consolidate packages, harden CI, and add fuzz tests ([d4f248e](https://github.com/musher-dev/musher-cli/commit/d4f248e868c44d84252bc5c2d0a674e2fe9d3c72))
* **env:** centralize env var access through internal/env wrapper ([7d000a0](https://github.com/musher-dev/musher-cli/commit/7d000a003ea8a4e3b4e0639eb5d99867270dba43))
* **env:** centralize env var access through internal/env wrapper ([c659cce](https://github.com/musher-dev/musher-cli/commit/c659ccef1171b08b412b73713abf40f33a25eb4c))


### Bug Fixes

* prevent data race on color.NoColor in parallel tests ([d218b37](https://github.com/musher-dev/musher-cli/commit/d218b37e545156521ccd94663aee6a03ca0e2786))

## [0.3.12](https://github.com/musher-dev/musher-cli/compare/v0.3.11...v0.3.12) (2026-04-05)


### Features

* add harness runtime executors, health checks, and bundle swap UI ([1ab1376](https://github.com/musher-dev/musher-cli/commit/1ab137659f152fbdbbaaa36ddc1ba7c16f90be24))
* add harness runtime executors, health checks, and bundle swap UI ([f1e8785](https://github.com/musher-dev/musher-cli/commit/f1e87859d34997bfc614205b1463a09bc5a392ce)), closes [#52](https://github.com/musher-dev/musher-cli/issues/52) [#56](https://github.com/musher-dev/musher-cli/issues/56)


### Bug Fixes

* normalize CRLF in skill frontmatter and close logger in test ([5fd2e29](https://github.com/musher-dev/musher-cli/commit/5fd2e293558cc32784ac1dd7e9c472eceedd59b6))
* use cross-platform binary in passthrough cancellation test ([fa6f4f9](https://github.com/musher-dev/musher-cli/commit/fa6f4f9734eb435398eba2e9b38ace2878d734ce))

## [0.3.11](https://github.com/musher-dev/musher-cli/compare/v0.3.10...v0.3.11) (2026-04-04)


### Features

* **tui:** polish input styling and add test coverage ([3524519](https://github.com/musher-dev/musher-cli/commit/352451997b9db183fa270f20291bbfa0742de097))
* **tui:** polish input styling and add test coverage ([b003848](https://github.com/musher-dev/musher-cli/commit/b003848700fae42039db2ad9f66e32189bb29b3c))

## [0.3.10](https://github.com/musher-dev/musher-cli/compare/v0.3.9...v0.3.10) (2026-04-03)


### Bug Fixes

* correct Codex harness skill and agent discovery ([56302bb](https://github.com/musher-dev/musher-cli/commit/56302bb2885aeb36bb0d8b2097ad40571d52ed49))
* correct Codex harness skill and agent discovery ([042b165](https://github.com/musher-dev/musher-cli/commit/042b1653b98778b94f5c75110728c6e24fe20204))
* handle JSON agents and ensure required Codex TOML fields ([2a89f6b](https://github.com/musher-dev/musher-cli/commit/2a89f6b51c33e6a70b08ef7e005c7bd02c6bfc58))
* handle regular file blocking directory creation in cwd mode ([bd69376](https://github.com/musher-dev/musher-cli/commit/bd693765753ae62418468a09fc3791adb02121ab))

## [0.3.9](https://github.com/musher-dev/musher-cli/compare/v0.3.8...v0.3.9) (2026-04-03)


### Features

* add agent injection support and test infrastructure ([78a854a](https://github.com/musher-dev/musher-cli/commit/78a854a12f05b25dd685f4dd69b51e43d71cfbf6))
* add agent injection support and test infrastructure ([44d5d72](https://github.com/musher-dev/musher-cli/commit/44d5d72c756215c0b6934d94731c54ca7caccd79))


### Bug Fixes

* pass -SkipCertificateCheck to Invoke-WebRequest on PowerShell 7+ ([a67636a](https://github.com/musher-dev/musher-cli/commit/a67636a3cc4651fac7ad4b9c46cf4527816ff7ed))
* use context.WithTimeout instead of nonexistent time.WithTimeout ([de27039](https://github.com/musher-dev/musher-cli/commit/de2703942e610018e01fdce1534ce40fe69e091a))

## [0.3.8](https://github.com/musher-dev/musher-cli/compare/v0.3.7...v0.3.8) (2026-04-02)


### Features

* add bundle pack command for local testing ([b5b2501](https://github.com/musher-dev/musher-cli/commit/b5b250139aef4705d9704f90a9ff964146c7443e))
* add bundle pack command for local testing ([9c4f176](https://github.com/musher-dev/musher-cli/commit/9c4f176f07121ad3f6ee293c0285430289ace461))


### Bug Fixes

* set TMP/TEMP env vars in runtime root test for Windows ([ace90e9](https://github.com/musher-dev/musher-cli/commit/ace90e93122cd254fb11224a899e401527cc5f34))

## [0.3.7](https://github.com/musher-dev/musher-cli/compare/v0.3.6...v0.3.7) (2026-04-01)


### Features

* JSON output mode, multi-file skills, and CLI polish ([d10c9fe](https://github.com/musher-dev/musher-cli/commit/d10c9feb87d5a3fd7e9fc604aab1c12630f340d4))
* JSON output mode, multi-file skills, and CLI polish ([097d434](https://github.com/musher-dev/musher-cli/commit/097d4345daa334c01d910d0fa4bfed57645d3641)), closes [#48](https://github.com/musher-dev/musher-cli/issues/48) [#46](https://github.com/musher-dev/musher-cli/issues/46)


### Performance Improvements

* **ci:** parallelize CI pipeline and fix NilAway timeout ([58f9f7f](https://github.com/musher-dev/musher-cli/commit/58f9f7fe045e4b3adbf41498725b04b3fa5ecb8f))

## [0.3.6](https://github.com/musher-dev/musher-cli/compare/v0.3.5...v0.3.6) (2026-03-31)


### Features

* add --no-tui persistent flag and consumer group constant ([8def4fb](https://github.com/musher-dev/musher-cli/commit/8def4fb51a2f8652808f9552ad62693ec0226c86))
* add cache management and consumer CLI foundations ([317e876](https://github.com/musher-dev/musher-cli/commit/317e8767a67d40ac88df2ab1f42f0ee28757c510))
* add consumer error constructors and path functions ([45626bc](https://github.com/musher-dev/musher-cli/commit/45626bc736129553402e8efef7a2efd472888311))
* add OCI pull path, TUI screens for auth/config/validate/push, and form components ([f07726c](https://github.com/musher-dev/musher-cli/commit/f07726cac8c0f4a1354fe9f11f42abe10331a84d))
* add package foundations for consumer CLI merge ([f0f4547](https://github.com/musher-dev/musher-cli/commit/f0f4547e4972cde3fcc6db2b7b26d80fd39cb709))
* add search/load consumer commands with TUI and claude harness provider ([7c31ee7](https://github.com/musher-dev/musher-cli/commit/7c31ee76f0a2426d3436cbfb9b7d72b475bc7182))
* **cache:** add cache management commands and content-addressable store ([3cc257c](https://github.com/musher-dev/musher-cli/commit/3cc257cb3694fa637d9f8055967275e0e1538e60))
* **client:** add bundle resolve, pull, and asset download endpoints ([0ed3a08](https://github.com/musher-dev/musher-cli/commit/0ed3a08bfd3efc658ae322e3ee0787710118e60e))
* **config:** add musher config list/get/set commands ([958505f](https://github.com/musher-dev/musher-cli/commit/958505f11a416a8fd850d173e1e9d452178b2f34))
* **harness:** add all 6 harness providers to registry ([e6e1339](https://github.com/musher-dev/musher-cli/commit/e6e133994b5046f9a7ffaa5eec7373b01e92adfe))
* **quality:** add comprehensive quality gates, linters, and 70%+ test coverage ([dfbf3e1](https://github.com/musher-dev/musher-cli/commit/dfbf3e16b4e6a2e1c88e476325081d8eb29f42ff))
* **run:** add musher run command for end-to-end bundle execution ([f7b9882](https://github.com/musher-dev/musher-cli/commit/f7b9882362a69f26fa3a771a8b8e4a871090d415))
* **testutil:** add integration test framework and dev:test-live task ([90c19db](https://github.com/musher-dev/musher-cli/commit/90c19db828b0884226a3aa6af0c3ca21dab63ec7))
* **testutil:** add shared test helpers package ([f16ee44](https://github.com/musher-dev/musher-cli/commit/f16ee44039e09142b84960f1401ffeb0946d3698))
* **tui:** add interactive home screen with Tokyo Night theme ([0820b87](https://github.com/musher-dev/musher-cli/commit/0820b871db430adfd2be46dd4343f4dbc90647f0))
* **tui:** expand home screen with USE/CREATE/MANAGE sections and status panel ([22c69f9](https://github.com/musher-dev/musher-cli/commit/22c69f9f16e7ca2343a4fefb6de4c4cdf223fc5f))
* **tui:** refactor search screen with centering, sliding window, and ref input ([259c6d9](https://github.com/musher-dev/musher-cli/commit/259c6d985dbc8d2ccaaeb621bae9baa4dd7f17ff))
* **update:** integrate background update agent into CLI lifecycle ([6a5eef8](https://github.com/musher-dev/musher-cli/commit/6a5eef80a3c8fa7c6c47e43dd926bbec5b5c4a85))


### Bug Fixes

* **ci:** pin nilaway version and reduce memory pressure in CI ([5cb4bc0](https://github.com/musher-dev/musher-cli/commit/5cb4bc094d6cdddcfa25f71b8f2820a1dcbf8f63))
* **ci:** replace printf %f with echo in coverage check for dash compat ([38a93a6](https://github.com/musher-dev/musher-cli/commit/38a93a66ac5005947201dd00d4ff88bfc426c26f))
* **ci:** resolve nilaway FieldByLabel nil panic and restore coverage floor ([e29bca2](https://github.com/musher-dev/musher-cli/commit/e29bca209aee8b2b5f72a0e6b559e402cf4d9a53))
* **test:** resolve macOS CI test failures in auth and paths ([d831400](https://github.com/musher-dev/musher-cli/commit/d831400aac42a82112b97ce149901cac5dc088f3))
* **test:** resolve Windows CI test failures in paths and probe ([92b5b0d](https://github.com/musher-dev/musher-cli/commit/92b5b0d9533ce60c5e9f157138a2f08067c674e7))
* **test:** skip NeedsElevation test on Windows ([0379190](https://github.com/musher-dev/musher-cli/commit/0379190a4ba6c6d1b60a954974c09b1b3fca09c3))

## [0.3.5](https://github.com/musher-dev/musher-cli/compare/v0.3.4...v0.3.5) (2026-03-28)


### Features

* align CLI with unified publish API and add yank --yes flag ([f454d4c](https://github.com/musher-dev/musher-cli/commit/f454d4cf26f68e87c0b2b5b0b571b1beb88cf570))
* align CLI with unified publish API and add yank --yes flag ([f191ff6](https://github.com/musher-dev/musher-cli/commit/f191ff6fe4aa9b25e8ee46095fc4e50c301c28ca))

## [0.3.4](https://github.com/musher-dev/musher-cli/compare/v0.3.3...v0.3.4) (2026-03-27)


### Features

* group auth commands, add remove command, and improve push UX ([6940881](https://github.com/musher-dev/musher-cli/commit/6940881d9ce5e03c09ad5ed10e18f6590b350256))
* group auth commands, add remove command, and improve push UX ([0df77c9](https://github.com/musher-dev/musher-cli/commit/0df77c9014497f4852dc7eaa38b7aebca5c6088c))

## [0.3.3](https://github.com/musher-dev/musher-cli/compare/v0.3.2...v0.3.3) (2026-03-27)


### Bug Fixes

* restore canonical go.sum to pass mod tidy check ([993c2e7](https://github.com/musher-dev/musher-cli/commit/993c2e7cbffd685ae5e2c36bc841ceaf32a8b98e))

## [0.3.2](https://github.com/musher-dev/musher-cli/compare/v0.3.1...v0.3.2) (2026-03-24)


### Features

* add `musher add` command and enhance init with interactive login ([46ce888](https://github.com/musher-dev/musher-cli/commit/46ce8887607ef6bde548a2ffb5494621c1d6ce6f))
* add musher add command and enhance init with interactive login ([81a2588](https://github.com/musher-dev/musher-cli/commit/81a25880b1045b52a8e4a3f3245155674b074943))

## [0.3.1](https://github.com/musher-dev/musher-cli/compare/v0.3.0...v0.3.1) (2026-03-23)


### Features

* add pull command to download bundles from registry ([17d4ea2](https://github.com/musher-dev/musher-cli/commit/17d4ea2155010c67697c6ba7b367526ce95fc43f))
* add pull command to download bundles from registry ([7e46299](https://github.com/musher-dev/musher-cli/commit/7e462997a82e37c466a2a0ce6d64960856961157))

## [0.3.0](https://github.com/musher-dev/musher-cli/compare/v0.2.2...v0.3.0) (2026-03-22)


### ⚠ BREAKING CHANGES

* musher.yaml field `publisher` renamed to `namespace`, version refs now use `:` separator (ns/slug:version) instead of `@`.

### Features

* add --publish-to-hub flag, asset kind aliases, and improved error messages ([c0946a3](https://github.com/musher-dev/musher-cli/commit/c0946a303cd17fce1e859d690834bd916dcb553d))
* add --publish-to-hub flag, asset kind aliases, and improved error messages ([cd81f00](https://github.com/musher-dev/musher-cli/commit/cd81f00170c8601a201d551f658e543acee95800))
* add hub subcommands, bundledef package, schemas, and pack/skills internals ([67e8be4](https://github.com/musher-dev/musher-cli/commit/67e8be4efd001e9e8b808021f455c6f4170d7003))
* add import command for skills from npm and local directories ([7b7e2dd](https://github.com/musher-dev/musher-cli/commit/7b7e2ddd39457ff2daf02d5988e6df5f8f2d9f6a))
* add visibility recovery flow and hub-readiness validation ([bdc9ca8](https://github.com/musher-dev/musher-cli/commit/bdc9ca89f5901b74a967c6e91afd39d6ec42b917))
* enrich hub listing creation, remove star/unstar and user profile endpoints ([999e1c4](https://github.com/musher-dev/musher-cli/commit/999e1c4debb9a83d47d62cbe961a7c125e7d9236))
* initial musher CLI scaffold ([2bc990b](https://github.com/musher-dev/musher-cli/commit/2bc990bd0f00739f8e7ed3d174e0b96239313385))
* overhaul init command with templates, rename publisher to namespace in hub commands ([42a0348](https://github.com/musher-dev/musher-cli/commit/42a0348df95a6f0c04ca19e735d6cd2da37c1582))
* rename asset types, camelCase push payload, parse RFC 9457 errors, relax schema limits ([1459f65](https://github.com/musher-dev/musher-cli/commit/1459f65d2c1b34a23951044ff71daa24f6b10eab))
* use GET /v1/publisher/me for identity across login, whoami, and init ([4d709db](https://github.com/musher-dev/musher-cli/commit/4d709dbdaae0cff3c4c04b0446361d83a590d4d9))


### Bug Fixes

* add visibility and license to init templates, improve publish error hints ([b448da2](https://github.com/musher-dev/musher-cli/commit/b448da28be8b0559dd77bbc135250ef08c5688eb)), closes [#13](https://github.com/musher-dev/musher-cli/issues/13)
* **ci:** add [@latest](https://github.com/latest) to go install commands in Taskfile ([071c867](https://github.com/musher-dev/musher-cli/commit/071c8677dbf03ebfd7c1f5ede0e9d332a9bb460b))
* correct help text terminology and examples across CLI commands ([94ea2ce](https://github.com/musher-dev/musher-cli/commit/94ea2ce0ab28e51d7c3618d4f5dd766c52a71fd2))
* improve error messages for missing arguments and remove import/pack commands ([910f2c4](https://github.com/musher-dev/musher-cli/commit/910f2c4b429c6993a2364025f58bad8930b5b750))
* isolate init tests from host credentials ([8d35efd](https://github.com/musher-dev/musher-cli/commit/8d35efda1ba4656a87a8611c5ad13cb88c3440fe))
* make init template private by default, remove public-only fields ([98fb795](https://github.com/musher-dev/musher-cli/commit/98fb795655c735933d13240fee79d56ca2cf4167))
* use colon separator in version display for copy-pastable refs ([c1ab86f](https://github.com/musher-dev/musher-cli/commit/c1ab86f53dd412ee3770dedaedeee5f550544e64))
* use errors.Is for wrapped os.ErrNotExist checks ([869765b](https://github.com/musher-dev/musher-cli/commit/869765b63bf0dd1129ef2ae700d6418b437ee31e))
* use standard Unix permissions for project files created by init and import ([4c1b6c2](https://github.com/musher-dev/musher-cli/commit/4c1b6c264d76bb4e6e55ca44d29b7d48c6c72bb7))
* warn when running under sudo, improve auth error hint ([e134866](https://github.com/musher-dev/musher-cli/commit/e1348661932adf946d1098ac6168fc69a2d37a66))


### Code Refactoring

* reshape CLI for v1 GA — rename publisher to namespace, remove hub commands, add unyank ([87ed4bb](https://github.com/musher-dev/musher-cli/commit/87ed4bbcee54ac3c94c899aa501771ab6592ae1d))

## [0.2.2](https://github.com/musher-dev/musher-cli/compare/v0.2.1...v0.2.2) (2026-03-22)


### Features

* add --publish-to-hub flag, asset kind aliases, and improved error messages ([c0946a3](https://github.com/musher-dev/musher-cli/commit/c0946a303cd17fce1e859d690834bd916dcb553d))
* add --publish-to-hub flag, asset kind aliases, and improved error messages ([cd81f00](https://github.com/musher-dev/musher-cli/commit/cd81f00170c8601a201d551f658e543acee95800))

## [0.2.1](https://github.com/musher-dev/musher-cli/compare/v0.2.0...v0.2.1) (2026-03-20)


### Features

* add visibility recovery flow and hub-readiness validation ([bdc9ca8](https://github.com/musher-dev/musher-cli/commit/bdc9ca89f5901b74a967c6e91afd39d6ec42b917))

## [0.2.0](https://github.com/musher-dev/musher-cli/compare/v0.1.0...v0.2.0) (2026-03-20)


### ⚠ BREAKING CHANGES

* musher.yaml field `publisher` renamed to `namespace`, version refs now use `:` separator (ns/slug:version) instead of `@`.

### Features

* add hub subcommands, bundledef package, schemas, and pack/skills internals ([67e8be4](https://github.com/musher-dev/musher-cli/commit/67e8be4efd001e9e8b808021f455c6f4170d7003))
* add import command for skills from npm and local directories ([7b7e2dd](https://github.com/musher-dev/musher-cli/commit/7b7e2ddd39457ff2daf02d5988e6df5f8f2d9f6a))
* enrich hub listing creation, remove star/unstar and user profile endpoints ([999e1c4](https://github.com/musher-dev/musher-cli/commit/999e1c4debb9a83d47d62cbe961a7c125e7d9236))
* initial musher CLI scaffold ([2bc990b](https://github.com/musher-dev/musher-cli/commit/2bc990bd0f00739f8e7ed3d174e0b96239313385))
* overhaul init command with templates, rename publisher to namespace in hub commands ([42a0348](https://github.com/musher-dev/musher-cli/commit/42a0348df95a6f0c04ca19e735d6cd2da37c1582))
* rename asset types, camelCase push payload, parse RFC 9457 errors, relax schema limits ([1459f65](https://github.com/musher-dev/musher-cli/commit/1459f65d2c1b34a23951044ff71daa24f6b10eab))
* use GET /v1/publisher/me for identity across login, whoami, and init ([4d709db](https://github.com/musher-dev/musher-cli/commit/4d709dbdaae0cff3c4c04b0446361d83a590d4d9))


### Bug Fixes

* add visibility and license to init templates, improve publish error hints ([b448da2](https://github.com/musher-dev/musher-cli/commit/b448da28be8b0559dd77bbc135250ef08c5688eb)), closes [#13](https://github.com/musher-dev/musher-cli/issues/13)
* **ci:** add [@latest](https://github.com/latest) to go install commands in Taskfile ([071c867](https://github.com/musher-dev/musher-cli/commit/071c8677dbf03ebfd7c1f5ede0e9d332a9bb460b))
* correct help text terminology and examples across CLI commands ([94ea2ce](https://github.com/musher-dev/musher-cli/commit/94ea2ce0ab28e51d7c3618d4f5dd766c52a71fd2))
* improve error messages for missing arguments and remove import/pack commands ([910f2c4](https://github.com/musher-dev/musher-cli/commit/910f2c4b429c6993a2364025f58bad8930b5b750))
* isolate init tests from host credentials ([8d35efd](https://github.com/musher-dev/musher-cli/commit/8d35efda1ba4656a87a8611c5ad13cb88c3440fe))
* make init template private by default, remove public-only fields ([98fb795](https://github.com/musher-dev/musher-cli/commit/98fb795655c735933d13240fee79d56ca2cf4167))
* use colon separator in version display for copy-pastable refs ([c1ab86f](https://github.com/musher-dev/musher-cli/commit/c1ab86f53dd412ee3770dedaedeee5f550544e64))
* use errors.Is for wrapped os.ErrNotExist checks ([869765b](https://github.com/musher-dev/musher-cli/commit/869765b63bf0dd1129ef2ae700d6418b437ee31e))
* use standard Unix permissions for project files created by init and import ([4c1b6c2](https://github.com/musher-dev/musher-cli/commit/4c1b6c264d76bb4e6e55ca44d29b7d48c6c72bb7))
* warn when running under sudo, improve auth error hint ([e134866](https://github.com/musher-dev/musher-cli/commit/e1348661932adf946d1098ac6168fc69a2d37a66))


### Code Refactoring

* reshape CLI for v1 GA — rename publisher to namespace, remove hub commands, add unyank ([87ed4bb](https://github.com/musher-dev/musher-cli/commit/87ed4bbcee54ac3c94c899aa501771ab6592ae1d))

## Changelog
