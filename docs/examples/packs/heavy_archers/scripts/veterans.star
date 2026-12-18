# Sim script (docs/modding/sim-scripts.md): a trained Heavy archer reports
# for duty with a horn call (sound/sounds.yaml), and wounded Heavy archers
# recover 5 HP about once a minute (550 ticks of 109 ms at normal speed).
# The store counts the trained ones.

HEAVY = "heavy_archers.heavy_archer"

def trained(ev):
    s = store()
    s["trained"] = s.get("trained", 0) + 1
    message(ev.unit.owner, "heavy_archer_ready", at = ev.unit, sound = "horn")

def recover(ev):
    for p in range(3):
        for u in units(p, HEAVY):
            if u.hp < u.max_hp:
                heal(u, 5)

on("unit_trained", trained, object = HEAVY)
every(550, recover)
