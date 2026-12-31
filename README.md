<div align="center">

<img src="https://github.com/CoreLightMc.png?size=256" width="140" alt="CoreLight" />

# FakePlayers

**Simulated players for testing and benchmarking CoreLight servers and plugins.**

![Go](https://img.shields.io/badge/Language-Go-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![CoreLight](https://img.shields.io/badge/CoreLight-0.8.0-7C3AED?style=for-the-badge)
![Category](https://img.shields.io/badge/Category-Load%20Testing-8B5CF6?style=for-the-badge)
![License](https://img.shields.io/badge/License-LGPL--3.0-A78BFA?style=for-the-badge)

[**CoreLight**](https://github.com/CoreLightMc/CoreLight) · [**Plugin Documentation**](https://github.com/CoreLightMc/CoreLight/blob/main/docs/api/guide.md) · [**Download**](https://github.com/CoreLightMc-Bundle/FakePlayers/archive/refs/heads/main.zip)

</div>

---

FakePlayers is a CoreLight plugin designed to simulate player activity in controlled testing environments. Simulated players join, explore, interact with blocks, fight and chat, allowing developers and server operators to evaluate performance and plugin behavior under load.

## Features

- Simulated player joining, movement, exploration and chat.
- Eight configurable behavior profiles, including building, mining and combat.
- Controlled spawn rate and player limits.
- Configurable block restoration and real-player attack restrictions.
- Live player activity and traffic reporting through commands.

## Getting Started

1. [Download the repository](https://github.com/CoreLightMc-Bundle/FakePlayers/archive/refs/heads/main.zip) and extract it.
2. Place the extracted plugin folder in your CoreLight server's `plugins/` directory.
3. Restart the server. CoreLight builds the plugin on its first load.

> **Compatibility:** Tested with CoreLight 0.8.0.

## Commands

Operators and the server console can use `/fake` with the `fakeplayers.use` permission.

| Command | Description |
| --- | --- |
| `/fake add 20` | Add 20 simulated players near you. |
| `/fake add 20 miner` | Add 20 players with the miner behavior. |
| `/fake add 20 miner lobby` | Add players in the specified world. |
| `/fake do fighter` | Change the behavior of all simulated players. |
| `/fake come` | Bring all simulated players to your location. |
| `/fake list` | Display counts, locations and traffic. |
| `/fake remove 5` | Remove the five most recently added players. |
| `/fake remove all` | Remove all simulated players. |

**Behavior profiles:** `player`, `walker`, `explorer`, `miner`, `builder`, `fighter`, `social`, `afk`.

## Configuration

The configuration file is generated on first startup at `plugin_data/FakePlayers/config.yml`.

| Setting | Default | Description |
| --- | --- | --- |
| `most` | `200` | Maximum simulated players, subject to the server's `max-players` limit. |
| `join-per-second` | `4` | Number of simulated players joining per second. |
| `blocks` | `true` | Allow simulated players to mine and build. |
| `restore-seconds` | `60` | Delay before modified blocks are restored. |
| `attack-players` | `false` | Allow attacks against real players. |

## Testing Notes

- Use a dedicated test world. Modified blocks are restored after the configured delay and during clean server shutdown; restoration is not guaranteed after a crash.
- Simulated players count toward the server's player limit and are visible to other plugins.
- For a load test, spawn the desired number of players, wait for them to join, then run `/timings 60`.

## License

Licensed under [LGPL-3.0](LICENSE).

<div align="center">

**Part of the CoreLight ecosystem.**

</div>
