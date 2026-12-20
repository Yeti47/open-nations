# Sim script (docs/modding/sim-scripts.md): every income period (299 ticks,
# the original's tax cadence) each finished building of this pack whose own
# resident is inside pays its owner through its city (earn), so the city's
# finances panel shows the pay as other earnings. The standing charge
# (objects gold:) is taken by the original's income tick, so the net gain
# is pay - charge.

PERIOD = 299

# building -> [its resident, gold per period]
PAY = {
    "offices.office": ["offices.clerk", 8],
    "offices.blackmarket": ["offices.fence", 12],
    "offices.massage_parlor": ["offices.masseuse", 10],
}

def staffed(b, resident):
    for id in b.occupants:
        u = entity(id)
        if u != None and u.object == resident:
            return True
    return False

def pay(ev):
    for building, rule in PAY.items():
        resident, gold = rule
        for b in buildings(-1, building):
            if b.state == "finished" and staffed(b, resident):
                earn(b.owner, b.city, gold)

every(PERIOD, pay)
