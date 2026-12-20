# Sim script (docs/modding/sim-scripts.md): every unit of every player
# regains 1 HP every 15 seconds (137 ticks of 109 ms at normal speed) while
# it is out of battle: it has lost no HP for 30 seconds. Buildings do not
# regenerate.
#
# The store keeps each living unit's last seen HP and the tick it last lost
# HP: {"<id>": [hp, tick]}. It is rebuilt on every pass, so dead units drop
# out.

EVERY = 137     # ticks between passes (~15 s)
CALM = 274      # ticks without losing HP before a unit heals (~30 s)
AMOUNT = 1      # HP per pass

def regenerate(ev):
    s = store()
    seen = s.get("seen", {})
    now = ev.tick
    out = {}
    for u in units(-1):    # every player's units (-1: all players)
        key = str(u.id)
        if key in seen:
            hp, hit = seen[key]
        elif u.hp < u.max_hp:
            hp, hit = u.hp, now    # hurt when first seen: maybe in battle, wait
        else:
            hp, hit = u.hp, now - CALM
        if u.hp < hp:
            hit = now
        if u.hp < u.max_hp and now - hit >= CALM:
            heal(u, AMOUNT)
            hp = min(u.hp + AMOUNT, u.max_hp)
        else:
            hp = u.hp
        out[key] = [hp, hit]
    s["seen"] = out

every(EVERY, regenerate)
