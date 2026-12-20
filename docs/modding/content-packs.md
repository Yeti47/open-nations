# Content packs

A content pack changes or extends the game's tables without touching code:
unit and building values, weapons, research, text, and new units, buildings,
weapons and research with their own PNG art and WAV sounds. Packs can also
ship [sim scripts](sim-scripts.md).

The project's own packs are in [`content-packs`](../../content-packs):
`bow_rebalance` (overrides only), `heavy_archers` (a new unit, weapon and
research, PNG art, sounds and a script), `armed_towers` (Look-out towers
that shoot, see [Building weapons](#building-weapons)), `regeneration` (a
script that heals units out of battle) and `offices` (buildings with their
own resident units that earn gold, see [Residents](#residents)).

## Installing and enabling packs

Packs live in `open-nations/Packs/<id>/` in your user data folder
(`~/.local/share` on Linux, `%AppData%` on Windows, `~/Library/Application
Support` on macOS), next to `Savegames`. Enable them in the main menu under
*Settings > Content packs*: switch packs on and off and set their order. The
list is stored in `port.json`.

Each release has the project's packs as
`open-nations-<version>-content-packs.zip`: copy the pack folders from its
`content-packs` folder into `Packs`.

For one run, `-packs a,b` replaces the list (`-packs off` disables all) and
`-packsdir DIR` reads packs from another folder:

```sh
go run ./cmd/game -packsdir content-packs -packs heavy_archers
```

Packs apply when a session starts (new mission, loaded save, network game),
never to a running game. If the enabled set has an error, the game keeps the
original tables and refuses to start sessions until it is fixed; the menu
shows the first problems and the log lists all of them with `file:line`.

## Layout

```
Packs/heavy_archers/
  pack.yaml            manifest (required)
  objects/*.yaml       unit and building overrides and new objects
  weapons.yaml         weapon overrides and new weapons
  research.yaml        research overrides and new research
  text/en.yaml         text per game language (en, de)
  text/de.yaml
  art/...              PNG sheets and the art files describing them
  sound/...            WAV files and sound/sounds.yaml
  scripts/*.star       sim scripts
```

Every file except the manifest is optional. Files are read in the lexical
order of their paths. Any file may be YAML (`.yaml`, `.yml`) or JSON
(`.json`), but not both for one name.

```yaml
# pack.yaml
id: heavy_archers          # [a-z0-9_]+, unique, equal to the folder name
name: Heavy Archers        # shown in the menu
version: 1.2.0             # free text, shown and recorded in saves
format: 1                  # pack format version
authors: [Someone]
description: Adds a heavy archer and rebalances bows.
depends: [bow_rebalance]   # packs that must be enabled before this one
conflicts: [old_archers]   # packs that must not be enabled with it
```

## YAML rules

- Decoding is strict: an unknown key, a key given twice or a value of the
  wrong type is an error. The field's type decides how a value is read (`no`
  in a text field is the text "no").
- One document per file. Anchors, aliases and merge keys (`<<: *base`) work.
- Game values are integers; there are no fractional fields.
- Text is UTF-8 in the file and must fit the game's single-byte Western
  European character set (Windows-1252).

## Identifiers

Packs name records by stable ids, never by display text or position:

| Record | Id | Example |
|---|---|---|
| unit or building | `<faction>.<english name>` | `amazons.archer`, `pimmons.town_hall`, `sajiki.berserker` |
| resource | its English name | `wood`, `stone`, `iron`, `food`, `weapons`, `chocolate_cake`, `mushroom_juice`, `lollipop_maggots`, `raw_material` |
| weapon | `weapon.<name>` | `weapon.battle_bow`, `weapon.crossbow`, `weapon.heal` |
| research | `research.<faction>.<english name>` | `research.amazons.metallurgy` |
| visual effect | `effect.<number>` | `effect.3` |
| a pack's own record | `<pack id>.<name>` | `heavy_archers.heavy_bow` |

Factions are `amazons`, `pimmons` and `sajiki`. Names are lower case with
other characters turned into `_`. The complete table is in
[`internal/pack/ids.go`](../../internal/pack/ids.go). A numeric form works
wherever an id does: `{layer: 0, slot: 29}`, `{weapon: 3}`,
`{research: 15, faction: amazons}`.

## How packs combine

- Enabled packs apply in their list order; `depends` must come earlier.
- An override names only the fields it changes; a later pack wins field by
  field.
- Records cannot be deleted. To withdraw an object, lock it behind research
  nobody can reach or raise its costs.
- Validation runs on the combined result, so a later pack can fix an earlier
  one.
- New records get ids from reserved ranges, assigned in pack, file and record
  order: units and buildings from slot 256, research from 256 per faction,
  weapons from 128. The same pack set gives the same ids on every machine.

## Objects (`objects/*.yaml`)

```yaml
override:
  amazons.archer:
    max_hp: 120
    costs: {wood: 2, iron: 1}
    gold: 40                      # unit: training gold
  amazons.barracks:
    gold: 12                      # building: standing charge

new:
  heavy_archer:                   # becomes heavy_archers.heavy_archer
    extends: amazons.archer       # required
    max_hp: 200
    weapon: heavy_archers.heavy_bow
    producer: amazons.barracks
    research: heavy_archers.heavy_bows
    art: art/heavy_archer.yaml    # optional, else the base's art
    sound: sound/draw.wav         # a pack WAV or an original sound id
```

| Key | Applies to | Range | Meaning |
|---|---|---|---|
| `max_hp` | unit, building | 1..100000 | hit points; also scales training time and combat levels |
| `sight` | unit, building | 0..32 | sight radius |
| `max_workers` | building | 0..16 | workers it employs |
| `max_occupants` | building | 0..16 | units it holds |
| `costs` | unit, building | resource → 0..9999 | resources to build or train |
| `gold` | all | 0..99999 | unit: training gold; building: standing charge; resource: price |
| `producer` | unit, building | a building of the faction, or `none` | where a unit is trained / what makes a building available |
| `research` | unit, building | research of the faction, or `none` | research that unlocks it |
| `weapon` | unit, building | a weapon id or `none` | a building takes only a ranged weapon and then shoots by itself ([Building weapons](#building-weapons)) |
| `step_cost` | unit | 4 × 1..99 | movement delays by terrain |
| `sound_frame` | unit, building | -1..63 | the animation frame of its effect (delays a hit) |
| `door` | building | each -8..8, outside the footprint | exit cell |
| `storage` | building | 0..9999 | storage room |
| `wish_residents`, `min_residents` | building (and `wish_residents` on luxury goods) | 0..999 | wish thresholds |
| `resident` | building | a unit of the faction, or `none` | the unit the building asks for when its site is done; it works only once one has walked in ([Residents](#residents)) |
| `unique` | building | `true` or `false` | one per city (sites included); a copy inherits it from the record it extends |
| `message` | all | an advisor message id | |
| `group` | unit, building | 0..63 | grouping in the build lists |
| `sound`, `sound_set`, `impact` | unit, building | sound id / -1..7 / `effect.<n>` or `none` | presentation only |

New objects may also set `footprint: [rows, cols]` (1..4 each, buildings)
and `counts_as_base: false` ([Residents](#residents)).

A record's faction, kind, class and behaviour flags (other than `unique`)
cannot be changed. A new
object copies the record it `extends` (an original or an earlier pack object
of the same faction and kind) and **behaves as it**: a clone of a Look-out
tower counts as a Look-out tower for the game rules, mission goals and the
AI's lookups, while it is stored as its own object. The computer players
never build or train new objects themselves.

## Residents

Some buildings need a particular unit before they work: a Bank its Scholar,
an Embassy its Diplomat. When such a site is finished, the building asks for
its `resident`; an idle unit of that kind walks in, and only then does the
building count as finished. A pack can give any building a resident,
including a unit of its own.

By default a new object counts as one of the object it extends: a building
copied from the Bank is "the city's Bank" (and raises the tax like one), and
a unit copied from the Scholar answers every building that asks for a
Scholar. `counts_as_base: false` keeps the copied behaviour but stops that:
the object is no longer one of its base, and a unit with it answers only a
building that asks for it by name. A unique building counts with its base
(a copy of the Bank can't stand beside a Bank) unless it sets
`counts_as_base: false`: then it is unique on its own.

```yaml
# The offices pack (content-packs/offices)
new:
  clerk:
    extends: pimmons.scholar
    counts_as_base: false        # never sent to a Laboratory or a Bank
    gold: 30
    research: offices.bookkeeping
  office:
    extends: pimmons.bank
    counts_as_base: false        # not the city's Bank: no ×1.5 tax
    resident: offices.clerk
    unique: false                # the Bank's one-per-city rule lifted
    research: offices.bookkeeping  # its own research, after the Marketplace
    footprint: [2, 2]
    door: [1, -1]
    costs: {wood: 8, stone: 6, iron: 0}
    gold: 2
```

The offices pack pays its buildings from a script: a finished office with
its clerk inside earns a little gold every 299 ticks
(`scripts/offices.star`). Each building and its unit share one new
research (`research.yaml`: Bookkeeping, Smuggling, Massage; 60 points
after the Marketplace).

## Building weapons

A building with a ranged `weapon` (a range and a projectile) shoots by
itself once it is finished, like an out-post with an Archer inside, but
without the garrison: it fires at enemy units and buildings within its
weapon's reach, about `range × 1.5` cells beyond the unit reach (13 cells
for range 6), at nations it is at war with or has no treaty with, never at
Diplomats. Arrows fly from the building, the shot plays the sound of a unit
that carries the same weapon, and the victims' nation comes to attack the
building as it would attack an Archer. An out-post that also gets a weapon
fires its own shot as well as its garrison's.

```yaml
# objects/towers.yaml
override:
  amazons.look_out_tower:
    weapon: weapon.battle_bow
    max_hp: 800
```

Hunters hardly hurt buildings, so against them a tower's fire rate matters
more than its hit points; ranged units and catapults are what can take one.
No original building has a weapon, so this changes nothing without a pack.

## Weapons (`weapons.yaml`)

```yaml
override:
  weapon.battle_bow: {damage: [30, 45], range: 7, reload: 50, hit_chance: 85}
new:
  heavy_bow: {extends: weapon.battle_bow, damage: [45, 60], speed: 900}
```

| Key | Range | Notes |
|---|---|---|
| `damage: [min, max]` | 0 ≤ min ≤ max ≤ 9999 | healing weapons need min < max |
| `range` | 0..16 | cannot switch between 0 (melee) and ranged |
| `speed` | 0..5000 | projectile speed; 0 only for melee |
| `reload` | 1..1000 | |
| `hit_chance` | 1..100 | percent |
| `projectile` | `effect.<n>` or `none` | |

Weapon changes apply to units in loaded saves at once.

## Research (`research.yaml`)

```yaml
override:
  research.amazons.metallurgy: {cost: 80}
new:
  heavy_bows:
    faction: amazons
    cost: 120
    prerequisites: [research.amazons.metallurgy]
    tech: 25
```

- `cost` 1..9999; `prerequisites` up to three research ids of the same
  faction, without cycles.
- `tech` (new research only): already researched at the start of a mission
  whose tech level is at least this value; omitted, never.
- New research is listed after the original entries in the research and
  history panels. The computer players never pick it.

## Art (PNG)

Without art, a new object looks like the object it extends. An object's
`art:` points to an art file (a path inside the pack); the images it names are
relative to the art file. Images are RGBA PNGs with straight alpha. Units and
buildings may have art; resources and animals may not.

```yaml
# a unit
hotspot: [32, 54]          # the ground anchor in frame pixels
icon: icon.png             # panel icon, at most 45x45
sets:
  walk:     {sheet: walk.png, frame: [64, 64], frames: 8}
  work_alt: {sheet: shoot.png, frame: [64, 64], frames: 10, fps: 12}
```

```yaml
# a building
hotspot: [96, 120]
icon: icon.png
site:     {sheet: site.png, frame: [192, 160], frames: 10}
finished: {image: finished.png}
door:     {sheet: door.png, frame: [24, 30], frames: 4, offset: [80, 96], fps: 10}
work:     [{sheet: smoke.png, frame: [32, 48], frames: 8, offset: [120, 10], fps: 8, mode: loop}]
ambience: [{sheet: bird.png, frame: [16, 16], frames: 6, offset: [20, 30], fps: 10, mode: once}]
```

- **Unit sets** are `walk`, `work_alt`, `work`, `idle` and `carry`. A sheet has
  8 rows, one per facing, starting with north and going clockwise, and one
  column per frame. `inherit` takes the base object's set. The sets must be
  **exactly** those the base unit has (the Archer has `walk` and `work_alt`),
  because the game rules ask which animations exist.
- **Buildings**: `site` has exactly 10 frames (the construction stages);
  `finished` is the completed picture; `door`, `work` and `ambience` are
  layers placed by `offset` from the finished picture's top-left corner.
  `mode` is `loop`, `pingpong`, `once` or `backward`. `fps` 0 means 10.
- Missing parts come from the object it extends, down to the original art.
- Limits: frames 1..512 px a side, 1..64 frames, `fps` 0..60, offsets within
  ±1024, the finished picture at most 1024×1024; a sheet is exactly
  frames × frame size.
- Pixels with alpha above 192 are clickable. Shadows are semi-transparent
  pixels.
- An override may give an original object new art (a reskin).

## Sounds (WAV)

- PCM WAV, 8 or 16 bit, mono or stereo, any sample rate.
- `sound:` on an object takes an original sound id (1..69) or a WAV path in
  the pack; pack sounds get ids from 70.
- `sound/sounds.yaml` replaces original sounds and names sounds for scripts:

```yaml
replace: {57: sound/move.wav}   # the original sound 57 plays this file
named:   {horn: sound/horn.wav} # message(..., sound = "horn") in scripts
```

## Text (`text/<lang>.yaml`)

```yaml
objects:
  heavy_archers.heavy_archer: {name: Heavy archer}
  amazons.archer: {name: Bowwoman}
research:
  heavy_archers.heavy_bows: {name: Heavy bows, description: Bows for strong arms.}
labels: {75: Back}              # interface text by id
mentor: {12: "..."}             # advisor messages by id
messages: {ready: "Your heavy archers are ready."}   # for scripts
```

`<lang>` is the game language (`en`, `de`); a pack may ship either or both. A
new object without a name in the current language uses the pack's first text
file. Limits: object name 63 bytes, research name 31, description 159.

## Saves and multiplayer

- A pack that changes anything the simulation reads (values, new records,
  scripts, city names) gives the pack set a **digest**. Packs that change only
  art, sound or text have none, and the game behaves as without packs.
- Saves stay in the original format. With a digest, the game writes
  `SAVEGAME.NNN.packs.json` next to the save. Such a save loads only with
  exactly the same pack set; the message names the packs it needs. Saves with
  new objects cannot be loaded by the original game.
- In a network game every player needs the same pack set (same digest); the
  lobby refuses others and names the host's packs. Art, sound and text may
  differ between players.
