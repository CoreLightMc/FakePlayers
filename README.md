# FakePlayers

Fake players for testing a [CoreLight](https://github.com/CoreLightMc/CoreLight) server. They join, walk, dig, build, fight and chat, so you can see how your server and your plugins behave with many players online.

## Installation

1. Download this repository as a ZIP and unpack it.
2. Put the folder into the `plugins` folder of your server.
3. Restart the server. The first start takes a little longer, because the plugin is built.

Tested with CoreLight 0.8.0.

## Commands

Operators and the console can use `/fake` (permission `fakeplayers.use`).

| Command | What it does |
|---|---|
| `/fake add 20` | Adds 20 fake players near you |
| `/fake add 20 miner` | Adds 20 with one behaviour |
| `/fake add 20 miner lobby` | Adds them in the world `lobby` |
| `/fake do fighter` | Changes the behaviour of all of them |
| `/fake come` | Brings all of them to you |
| `/fake list` | Shows how many there are, where they are and their traffic |
| `/fake remove 5` | Removes the newest five |
| `/fake remove all` | Removes all of them |

Behaviours: `player` (a bit of everything), `walker`, `explorer`, `miner`, `builder`, `fighter`, `social`, `afk`.

## Settings

The settings are in `plugin_data/FakePlayers/config.yml`, which is made at the first start. The ones you are most likely to change:

| Setting | Default | Meaning |
|---|---|---|
| `most` | `200` | The most fake players at a time. `max-players` in `server.properties` counts as well |
| `join-per-second` | `4` | How many join each second |
| `blocks` | `true` | Whether they may dig and build |
| `restore-seconds` | `60` | When their blocks are put back |
| `attack-players` | `false` | Whether they may attack real players |

## Good to know

- Blocks they change are put back after a while and when the server stops. After a crash they are not, so test in a world that may change.
- They count as players for `max-players` and for other plugins.
- For a load test, add them, wait until all have joined and run `/timings 60`.

## License

[LGPL-3.0](LICENSE)
