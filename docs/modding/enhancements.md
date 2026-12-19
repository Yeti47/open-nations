# Enhancements

Open Nations plays like the original by default. Enhancements are optional
additions that change only presentation or controls; none of them changes
the game rules, saves or network games.

Turn them on in the game (*Settings > Graphics > Enhancements* for display,
*Settings > Control > Enhancements* for the mouse, *Settings > Sound >
Enhancements* for the master volume) or for one run with
`-enhance`, a comma list:

```sh
go run ./cmd/game -enhance wide,upscale,fullscreen
go run ./cmd/game -enhance wide,scale=150
go run ./cmd/game -enhance volume=60       # master volume 60 %
go run ./cmd/game -enhance off              # none, whatever is stored
```

The choices made in the menu are stored in `port.json`.

## Wide view (`wide`, `scale=`)

The original has a 1024×768 (or 800×600) screen with the side panel on the
right. The wide view uses the whole window instead: the map gets the extra
width and the interface is scaled.

- `scale=auto` (the default) makes the panel fill the window height. At
  1920×1080, 2560×1440 and 3840×2160 the game sees a 1365×768 screen, so the
  map is 1173 pixels wide instead of 832.
- `scale=N` fixes the interface scale at N percent (100–300) and shows more
  map. The screen never gets smaller than 1024×768.
- High-DPI displays get their real pixel resolution.

## Smooth textures (`upscale`)

When the map is scaled up, its art is drawn at twice its size through a
pixel-art scaler and then filtered, instead of being stretched with hard
pixel edges. `upscale=xbr` (the default) uses xBR, `upscale=scale2x` uses
Scale2x. Pack art is scaled the same way.

## Fullscreen (`fullscreen`)

Native-resolution fullscreen; F11 toggles it during play. It is most useful
together with the wide view.

## Middle-drag panning (`drag_pan`)

Holding the middle mouse button grabs the map and pans it with the mouse.
Edge scrolling is off while it is enabled. Turn it on under *Settings >
Control > Enhancements*.

## Master volume (`volume=`)

One slider that lowers every sound at once (effects, voices, music and the
videos), on top of the original's own sliders. It is under *Settings >
Sound > Enhancements*; `volume=N` sets it to N percent (0–100) for one
run.
