package main

import "github.com/Yeti47/open-nations/internal/sim"

// issue sends a player command. Single player applies it at once for the
// local player and returns the order's result, as the direct World call
// did.
func (g *game) issue(c sim.Command) int32 {
	if g.sim == nil {
		return 0
	}
	c.Player = int32(g.player)
	if g.net != nil {
		// A network game sends it; it runs on every peer when its turn
		// comes (the server stamps the player).
		g.net.ls.Issue(c)
		return issuedResult
	}
	return g.sim.Apply(c)
}

func boolArg(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

// selectionArg is a command's optional selected entity.
func selectionArg(id uint16, ok bool) []uint16 {
	if !ok {
		return nil
	}
	return []uint16{id}
}
