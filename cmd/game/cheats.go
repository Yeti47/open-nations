package main

import (
	"strings"

	"github.com/Yeti47/open-nations/internal/sim"
)

// The original character handler at compares the suffixes of a
// ten-character buffer against table using __strcmpi.
const cheatBufferSize = 10

// The resource branch at uses the table index minus one.
var resourceCheats = [...]string{
	"RAIN", "LUMBERJACK", "STONEMASON", "IRONMAN", "IAMHUNGRY", "WARTIME", "CHOCO", "JUICE", "LOLLY",
}

func (g *game) typeCheats(chars []rune) {
	if g.sim == nil || g.save == nil || g.rename != nil || g.endText != "" {
		return
	}
	for _, ch := range chars {
		if ch == '+' || ch == '-' {
			continue // the original handles these as zoom before updating the buffer
		}
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if ch > 127 {
			ch = 0 // non-ASCII text breaks a code
		}
		copy(g.cheatInput[:], g.cheatInput[1:])
		g.cheatInput[cheatBufferSize-1] = byte(ch)
		input := string(g.cheatInput[:])
		switch {
		case strings.HasSuffix(input, "CASHCOW"):
			if p, ok := g.save.PlayerByID(g.player); ok {
				sim.AddGold(p, 5000)
			}
		case strings.HasSuffix(input, "MAGICEYE"):
			g.fog = !g.fog
			if g.renderer != nil {
				g.renderer.SetFog(g.fog)
			}
			g.minimapOpts.Fog = g.fog
			g.minimapDirty = true
		case strings.HasSuffix(input, "WINNER"):
			if g.save.Campaign != 4 {
				g.missionEnd(int32(g.player), sim.MissionWon)
				return
			}
		default:
			for resource, code := range resourceCheats {
				if !strings.HasSuffix(input, code) {
					continue
				}
				if p, ok := g.save.PlayerByID(g.player); ok {
					if city, ok := p.ActiveCity(); ok {
						sim.CityDeposit(city, resource, 50)
					}
				}
				break
			}
		}
	}
}
