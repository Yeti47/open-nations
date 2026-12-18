# Multiplayer server

Network games (2–3 human players on Infinite maps, with computer players
filling free slots) run through `cmd/lobby`, a small relay server. It never
runs the game and needs no game files. Every player's game simulates the same
match in lockstep; the server forwards commands, keeps the lobbies and checks
that every player runs the same version, game data and content packs.

## Running it

```sh
# plain HTTP, for a LAN or behind a TLS reverse proxy
OPEN_NATIONS_SECRET=choose-a-secret go run ./cmd/lobby -listen :7480

# serving TLS itself
go run ./cmd/lobby -listen :7480 -tls-cert cert.pem -tls-key key.pem -secret-file /etc/open-nations/secret
```

| Flag | Default | |
|---|---|---|
| `-listen` | `:7480` | address to listen on |
| `-secret-file` | `$OPEN_NATIONS_SECRET` | file holding the server secret |
| `-tls-cert`, `-tls-key` | | serve `wss://` directly |
| `-trust-proxy` | off | take client addresses from `X-Forwarded-For` behind a proxy |
| `-max-lobbies` | 64 | lobbies at once |
| `-max-conns` | 256 | connections at once |
| `-grace` | 120s | how long a dropped player may rejoin before an AI takes over |

Players must know the secret to connect. Clients send it only over an
encrypted connection (`wss://`, `https://`) or to a server on the same
machine, so put an internet-facing server behind TLS.

## Playing

In the main menu, open *Multi-player* and enter the server address (for
example `wss://games.example.org` or `ws://localhost:7480`), the secret and
your name; they are stored in `port.json`, readable only by you. Create a
session or join one, pick a faction and mark yourself ready; the host starts
the game.

- Network games run at normal speed; F5–F7, cheats and saving are single
  player only.
- F1–F4 open the chat line; Pause pauses for everyone.
- A player who loses the connection reconnects automatically and can rejoin
  the running game. After the grace period a computer player takes over their
  nation.
- Every player needs the same Open Nations version, the supported game
  release and the same content packs.
