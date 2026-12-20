# Sim scripts

Content packs can ship scripts in [Starlark](https://github.com/google/starlark-go),
a small Python-like language, that react to game events and change the game
through a narrow set of actions. Scripts are deterministic: in a network game
every player runs them on the same events in the same order, on any machine.

The [`heavy_archers/scripts/veterans.star`](../../content-packs/heavy_archers/scripts/veterans.star) script
plays a horn when a Heavy archer is trained and slowly heals wounded ones.
The [`regeneration`](../../content-packs/regeneration/scripts/regen.star) pack
lets every unit out of battle regain 1 HP every 15 seconds; its store
remembers each unit's last HP to tell whether it was hit lately.

## Files

```
Packs/heavy_archers/
  scripts/main.star     every .star file in scripts/ is a module
  scripts/util.star     load("util.star", "f") reaches it
  text/en.yaml          messages: {volley_ready: "Your heavy archers are ready."}
```

Modules run once when the pack set is loaded, in pack order and then file
order. A module's top level only registers handlers; its globals are frozen
afterwards. A syntax error or a failing top level refuses the pack set with
`file:line`.

Scripts are part of the pack digest: a pack with scripts needs the same pack
set to load its saves and to join network games (see
[content packs](content-packs.md#saves-and-multiplayer)).

## Language rules

- No `time`, `json`, `math` or other modules. `load()` reaches only the same
  pack's `scripts/` files.
- No recursion. `while` loops and sets are available.
- Floats work, but values passed to actions must be integers: convert with
  `int()`.
- `print` writes to the log.
- Each handler call has a budget of 1,000,000 steps, and at most 10,000
  events are delivered per tick.
- An error while a handler runs is logged once per line and does not stop
  the game.

## Hooks

```python
def on_created(ev):
    if ev.unit.object == "heavy_archers.heavy_archer":
        message(ev.unit.owner, "volley_ready", at = ev.unit)

on("unit_created", on_created)
on("building_finished", on_tower, object = "heavy_archers.watchtower")
every(300, on_income)          # every 300 ticks
mission_check(on_check)
```

`on(event, fn, object = None)` registers a handler; with `object`, only
events about exactly that object id arrive. Handlers run in registration
order, at the end of the game tick in which the event happened.

| Event | When | Fields |
|---|---|---|
| `unit_created` | a unit is born, placed on the map or spawned by a script | `unit` |
| `unit_trained` | training turns a unit into another | `unit`, `from_object` |
| `unit_killed` | a unit dies | `unit` (as it was), `by` (attacker or `None`) |
| `building_finished` | construction completes | `building` |
| `building_destroyed` | a building's collapse ends | `building` (as it was) |
| `research_done` | a player completes research | `player`, `city`, `research` |
| `city_founded` | a city is founded | `player`, `city` |
| `every(n, fn)` | every `n` ticks | `tick` |

Entities in events are read-only snapshots with `id`, `object`, `role`,
`kind`, `owner`, `city`, `x`, `y`, `hp` and `max_hp`. Buildings also give
`state` (`"site"`, `"finished"` or `"inactive"`), `workers`, `occupants` (the
ids of the units inside) and `resident` (the id of the unit living there, or
`None`); for units these are `None`, `0`, `()` and `None`. Players and cities
are given by id; a city is identified by `(player, id)`.

`mission_check(fn)` calls `fn(player)` on every mission check (every 50
ticks), before the mission's own conditions. Returning `"won"` or `"lost"`
ends the mission for that player; `None` leaves it to the other checks.
Mission checks may read but not act.

## Actions

Actions return a result (an id or `True`) or `None` when refused; a refusal is
not an error, but a wrong argument type is.

| Action | Effect |
|---|---|
| `give_gold(player, n)` | adds (or with negative `n` takes) gold; ±1,000,000 per call |
| `earn(player, city, n)` | pays `n` gold (0..1,000,000) to the player as a city's earnings: the city's Finances panel shows it (below) |
| `give_stock(player, city, resource, n)` | adds or takes a resource (`"wood"`, ...) in a city's stock, ±9,999; deposits are capped by the storage |
| `spawn_unit(player, city, object, x, y)` | creates a unit of the player's faction on the free, passable cell (x, y); `city = None` for none |
| `damage(entity, n)` | lowers HP; at 0 a unit dies, a building collapses |
| `heal(entity, n)` | raises HP up to `max_hp` |
| `message(player, key, at = None, sound = None)` | shows the text `key` from the pack's `messages:` to a human player; `at` is an entity, a city or `(x, y)`; `sound` a name from `sound/sounds.yaml` `named:` or an original sound id 1..69 |
| `end_mission(player, "won" or "lost")` | ends the mission for the player |
| `command(player, op, ids = [], args = [])` | issues a player command with the normal ownership checks |
| `move(units, x, y)`, `attack(units, target)`, `train(building, object)`, `place(player, object, x, y)` | the common commands |

Gold a city makes should go through `earn` rather than `give_gold`. The
city's Finances panel then gets a "+ Other earnings" row after the income:
the gold scripts earned in that city over the last income period (299
ticks), counted in the balance. The row appears once a script has earned in
the city and is never shown otherwise, so cities without such income keep
the original panel. The offices example pays its buildings this way:

```python
earn(b.owner, b.city, 8)
```

Queries: `entity(id)`, `units(player, object = None)`,
`buildings(player, object = None)` (player `-1`: every player's), `player(id)` (`gold`, `cities`, `out`,
`ai`), `city(player, id)` (`owner`, `name`, `x`, `y`, `stock`, `residents`),
`tick()`, `researched(player, research)`.

`rand(n)` returns a number in `0 <= r < n` from the pack's own random
generator; it never disturbs the game's own random numbers.

## State

`store()` returns the pack's persistent dictionary, the only state that
survives between calls. Keys are strings; values are `None`, booleans,
integers, finite floats, strings, and lists or dictionaries of those. The
store and the random generator are saved with the game (in the pack sidecar
file) and checked in network games like the rest of the game state.

```python
def trained(ev):
    s = store()
    s["trained"] = s.get("trained", 0) + 1
```
