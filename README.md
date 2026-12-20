# Open Nations

Open Nations is an **unofficial, non-commercial fan reimplementation** of the
1999 real-time strategy game *Alien Nations* (German: *Die Völker*), written
in Go. It runs the original game's simulation, interface and missions on
modern systems and adds optional enhancements, content packs and Starlark
scripting for modders.

> **Open Nations contains no game content.** To play, you need your own copy of
> *Alien Nations*. Buy it on GOG:
> **<https://www.gog.com/en/game/alien_nations>**
> This is the exact version Open Nations supports.

*Alien Nations* was developed by Neo Software Produktions and published by
JoWooD; the rights are now held by THQ Nordic. Open Nations is **not
affiliated with, endorsed by or connected to** any of them. All trademarks
belong to their owners. See [LEGAL.md](LEGAL.md).

## What it is

- **A port, not a remake.** Open Nations reads the original data files (maps,
  art, sounds, text, missions, savegames) from your installation and runs the
  game on its own engine. It aims to behave like the original: the same
  economy, combat, AI and mission rules. Your original savegames load.
- **No original code or assets.** The repository holds only the project's own
  Go source, documentation and example content. The engine was written from
  the project's own analysis of the original's file formats and behaviour.
- **Multiplayer** for 2–3 players (with AI players) through a small relay
  server, `cmd/lobby`.
- **Optional enhancements**, off by default: a wide view for widescreen
  monitors, smooth upscaled textures, native fullscreen, middle-drag
  panning and a master volume.
- **Modding**: content packs in YAML (rebalance units, add new units,
  buildings, weapons and research, with your own PNG art and WAV sounds) and
  deterministic Starlark scripts. See [docs/modding](docs/modding).

## Download

Ready-built programs for Windows, Linux and macOS are on the
[releases page](https://github.com/Yeti47/open-nations/releases). Each
archive holds the game (`open-nations`), the multiplayer server
(`open-nations-lobby`) and the licence files; `SHA256SUMS` lists the
archives' checksums. `open-nations -version` prints the version.

The programs are not signed. Windows SmartScreen may warn on the first
start (*More info > Run anyway*). On macOS, remove the download quarantine
once with `xattr -dr com.apple.quarantine <unpacked folder>`.

## Getting the game files

1. Buy and install *Alien Nations* from
   [GOG](https://www.gog.com/en/game/alien_nations). Open Nations supports the
   English and the German version of that release. It checks the game's
   `Bin/AN.exe` and refuses other builds.
2. Start Open Nations. The first time, it opens the **game folder window**:
   type or paste the path of the installed game folder (the one holding `Bin`
   and `Data`), or pick it with *Browse*, and press *Start*. Open Nations
   only reads from that folder. Add a second folder for the other language.
   The list can be changed later under *Settings > Language > Game folders*.

The language of each folder is recognised automatically. With both languages
present, Open Nations asks which one to use and remembers the choice
(`-lang en|de` picks one for a run).

Alternatively, copy the game into `original/en/` or `original/de/` (each with
`Bin` and `Data`) next to the Open Nations program, in the
`open-nations/original/` folder of your user data folder, or in the working
directory; these are found without setup. For one run, `-install <folder>`
(repeatable) or `-installs <dir>` (one subfolder per language) replace all of
this, and `-setup` opens the game folder window first.

## Building and running

Requires Go 1.26 or newer. On Linux, Ebitengine needs the usual X11/OpenGL
and ALSA development headers (for example `libx11-dev libxrandr-dev
libxcursor-dev libxinerama-dev libxi-dev libgl1-mesa-dev libasound2-dev`),
unless you build with `CGO_ENABLED=0` as the release builds do.

```sh
go run ./cmd/game                              # main menu
go run ./cmd/game -mission amazons/0           # start a campaign mission directly
go run ./cmd/game -save path/to/SAVEGAME.000   # load a savegame
go run ./cmd/game -lang de                     # play the German install
go run ./cmd/game -enhance wide,upscale        # opt-in enhancements (see below)
go test ./...                                  # tests that need game files skip without them
```

Savegames go to `open-nations/Savegames` in your user data folder
(`~/.local/share` on Linux, `%AppData%` on Windows, `~/Library/Application
Support` on macOS). The settings file `an.cfg` (the original's format) and the
port's own `port.json` live in the user config folder.

The original single-player cheat codes work when typed during a game.

### Enhancements

All are off unless you enable them, in the game under *Graphics >
Enhancements*, *Control > Enhancements* and *Sound > Enhancements*, or with
`-enhance` for one run.
See [docs/modding/enhancements.md](docs/modding/enhancements.md).

| Enhancement | What it does |
|---|---|
| `wide` | uses the whole width of widescreen displays, with a scaled interface |
| `upscale[=xbr\|scale2x]` | smooths the map art when it is scaled up |
| `fullscreen` | native-resolution fullscreen (F11 toggles it) |
| `drag_pan` | pans the map while the middle mouse button is held |
| `volume=N` | master volume in percent, over every sound |

### Multiplayer

One player runs the relay server; it needs no game data. Use the release's
`open-nations-lobby`, the container image or the source:

```sh
OPEN_NATIONS_SECRET=choose-a-secret open-nations-lobby -listen :7480
docker run -d -p 7480:7480 -e OPEN_NATIONS_SECRET=choose-a-secret ghcr.io/yeti47/open-nations-lobby
OPEN_NATIONS_SECRET=choose-a-secret go run ./cmd/lobby -listen :7480
```

Players enter the server address, the secret and a name under
*Multi-player* in the main menu (Ctrl+V or the Paste button pastes the
address and the secret). Put the server behind TLS (or pass
`-tls-cert`/`-tls-key`) when it is reachable from the internet; the client only
sends the secret over `wss://`, or to a server on the same machine. See
[docs/modding/lobby.md](docs/modding/lobby.md).

## Modding

- [Content packs](docs/modding/content-packs.md): YAML overrides and new
  records, PNG art, WAV sounds, text.
- [Sim scripts](docs/modding/sim-scripts.md): Starlark hooks and actions.
- The project's own packs are in [content-packs](content-packs):
  `offices` (a gold income per nation: a new building and its resident
  unit), `heavy_archers` (a new unit, weapon and research), `armed_towers`
  (Look-out towers that shoot), `regeneration` (units heal out of battle)
  and `bow_rebalance` (value overrides only). Each release also has them
  as `open-nations-<version>-content-packs.zip`. Copy a pack's folder into
  your packs folder, or run them in place:

```sh
go run ./cmd/game -packsdir content-packs -packs heavy_archers
```

## Project layout

```
cmd/game/          the game: window, menus, input, audio
cmd/lobby/         the multiplayer relay server
internal/assets/   loaders for the original file formats and savegames
internal/sim/      the simulation: tasks, economy, combat, AI, missions
internal/engine/   sprites and the CPU reference compositor
internal/gfx/      the GPU map renderer
internal/ui/       panels, menus, fonts, minimap
internal/pack/     content packs
internal/script/   Starlark sim scripts
internal/enhance/  the opt-in enhancements and texture scalers
internal/lobby/, internal/netproto/, internal/netclient/   multiplayer
```

## Contributing

Issues and pull requests are welcome. Please never attach or commit files
from the original game (data files, executables, savegames, screenshots of
extracted art); they cannot be accepted.

## License

Open Nations' own code and content are released under the [MIT License](LICENSE).
This does not cover *Alien Nations* itself, its files or its trademarks.
Third-party code is listed in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
