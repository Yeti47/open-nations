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

### Container image

Every release also publishes the server as
`ghcr.io/yeti47/open-nations-lobby` (linux/amd64 and linux/arm64; tags
`1.2.3`, `1.2` and `latest`). It runs as an unprivileged user and listens on
port 7480:

```sh
docker run -d --name open-nations-lobby -p 7480:7480 \
    -e OPEN_NATIONS_SECRET=choose-a-secret ghcr.io/yeti47/open-nations-lobby

# the secret from a file instead of the environment
docker run -d -p 7480:7480 -v /etc/open-nations/secret:/run/secret:ro \
    ghcr.io/yeti47/open-nations-lobby -secret-file /run/secret
```

Arguments after the image name are passed to the server. Behind a reverse
proxy add `-trust-proxy`. To keep saved network games, give the server a
directory on the image's `/data` volume:

```sh
docker run -d -p 7480:7480 -e OPEN_NATIONS_SECRET=choose-a-secret \
    -v open-nations-data:/data ghcr.io/yeti47/open-nations-lobby -saves /data/saves
```

### Flags

| Flag | Default | |
|---|---|---|
| `-listen` | `:7480` | address to listen on |
| `-secret-file` | `$OPEN_NATIONS_SECRET` | file holding the server secret |
| `-tls-cert`, `-tls-key` | | serve `wss://` directly |
| `-trust-proxy` | off | take client addresses from `X-Forwarded-For` behind a proxy |
| `-max-lobbies` | 64 | lobbies at once |
| `-max-conns` | 256 | connections at once |
| `-grace` | 120s | how long a dropped player may rejoin before an AI takes over |
| `-saves` | | directory for saved network games; without it players cannot save |
| `-autosave` | 5m | how often a running game is saved automatically (`0` turns it off) |
| `-max-saves` | 100 | most saves kept; a new save replaces the oldest autosave |

Players must know the secret to connect. Clients send it only over an
encrypted connection (`wss://`, `https://`) or to a server on the same
machine, so put an internet-facing server behind TLS.

## Playing

In the main menu, open *Multi-player* and enter the server address (for
example `wss://games.example.org` or `ws://localhost:7480`), the secret and
your name; they are stored in `port.json`, readable only by you. Create a
session or join one, pick a faction and mark yourself ready; the host starts
the game.

- Network games run at normal speed; F5–F7, cheats and F12 are single
  player only.
- On a server started with `-saves`, *Save game* in the in-game menu saves
  the running game on the server, and the server also saves it every few
  minutes on its own. *Load game* on the session screen lists the saves:
  loading one opens a lobby limited to the saved nations. Whoever joins picks
  one of them (a player with the saved name gets their old nation). The host
  chooses for every empty nation whether the computer plays it or the game
  waits for a player, who can then join from the session list ("free
  seat").
- F1–F4 open the chat line; Pause pauses for everyone.
- A player who loses the connection reconnects automatically and can rejoin
  the running game. After the grace period a computer player takes over their
  nation.
- Every player needs the same Open Nations version, the supported game
  release and the same content packs.
