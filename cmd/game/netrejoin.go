package main

// Rejoining a network game: the seat's ticket in port.json, a resync's
// reload of the World, the reconnect after a lost connection and the
// rejoin from the session list.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"github.com/Yeti47/open-nations/internal/assets"
	"github.com/Yeti47/open-nations/internal/i18n"
	"github.com/Yeti47/open-nations/internal/netclient"
	"github.com/Yeti47/open-nations/internal/netproto"
	"github.com/Yeti47/open-nations/internal/sim"
	"github.com/Yeti47/open-nations/internal/ui"
)

const (
	redialEvery  = 2 * time.Second  // B.7: a lost connection is redialled every 2 s
	redialGiveUp = 10 * time.Minute // well past any grace: the server refuses by then
)

// setTicket stores the running game's seat (nil clears it).
func (c *sessionConfig) setTicket(t *rejoinTicket) {
	if c == nil || c.port.Rejoin == t {
		return
	}
	c.port.Rejoin = t
	if err := savePortSettings(c.portPath, c.port); err != nil {
		log.Printf("net: rejoin ticket: %v", err)
	}
}

// snapshotEnv is the game data a snapshot's World loads with, as
// missionWorld gives a started one; count is Infinite.mdb's record count.
func (c *sessionConfig) snapshotEnv(reference int) (env sim.SnapshotEnv, count int, err error) {
	mdb, err := assets.LoadMDB(filepath.Join(c.dir, assets.CampaignFiles[4]))
	if err != nil {
		return env, 0, err
	}
	ms, ok := mdb.ByID(uint32(reference))
	if !ok {
		return env, 0, fmt.Errorf("Infinite.mdb has no record %d", reference)
	}
	tables, wdb, tdb := c.simTables()
	return sim.SnapshotEnv{Tiles: c.glob, ODB: c.odb, IDB: tables, Weapons: wdb, Texts: tdb, Mission: ms}, len(mdb.Records), nil
}

// netReload is a resync's snapshot: the World is replaced (every peer
// does, B.7) and the view rebuilt on it.
func (g *game) netReload(s netclient.Snapshot) {
	n := g.net
	w, err := n.ls.Reload(s, n.env)
	if err != nil {
		log.Printf("net: resync: %v", err)
		g.netStop(i18n.NetDesync)
		return
	}
	g.adoptWorld(w)
	n.reloads++
	if n.redial != nil {
		n.redial = nil
		g.messages.RemoveText(i18n.Text(g.uiRenderer.TextLang(), i18n.NetReconnecting))
	}
	log.Printf("net: reloaded the World at tick %d", w.Tick())
}

// adoptWorld moves the view onto a reloaded World: callbacks, props and
// derived lists are rebuilt; the camera, selection, control groups and
// messages stay (the entity ids are the snapshot's own).
func (g *game) adoptWorld(w *sim.World) {
	c := g.net.cfg
	props, err := c.loadProps(w.Savegame())
	if err != nil {
		log.Printf("net: resync props: %v", err)
	}
	groups := g.groups
	g.save, g.sim, g.props = w.Savegame(), w, props
	g.minimapTick = w.GameTicks()
	w.SetClockStep(clockStepMS)
	g.renderer.Prewarm(g.save)
	c.bindWorld(g, false)
	g.groups = groups
	g.refreshBuildItems()
	g.minimapDirty = true
	g.refreshPanel(int32(g.player))
}

// redial is the reconnect after a lost connection.
type redial struct {
	since, next time.Time
	dialing     chan dialResult
	cancel      context.CancelFunc
}

// netReconnect starts the reconnect when the game has a ticket.
func (g *game) netReconnect(now time.Time) bool {
	n := g.net
	if n.cfg == nil || n.cfg.port.Rejoin == nil || n.leaving {
		return false
	}
	n.redial = &redial{since: now, next: now}
	g.messages.PostText(i18n.Text(g.uiRenderer.TextLang(), i18n.NetReconnecting), ui.NeverExpires)
	return true
}

// netRedial dials again every redialEvery; a new connection says hello
// and asks for its seat back (netMessage: welcome → rejoin).
func (g *game) netRedial(now time.Time) {
	n, r := g.net, g.net.redial
	if r.dialing != nil {
		select {
		case res := <-r.dialing:
			r.dialing = nil
			if res.err != nil {
				log.Printf("net: reconnect: %v", res.err)
				if errors.Is(res.err, netclient.ErrRefused) || errors.Is(res.err, netclient.ErrInsecure) {
					g.netGiveUp()
				}
				return
			}
			n.sess.conn = res.conn
			n.ls.SetSender(res.conn)
			n.sess.send(netproto.Msg{T: netproto.THello, Proto: netproto.Version, Build: netclient.BuildID(),
				Digest: res.digest, Packs: n.cfg.packHello(), Name: netproto.Latin1ToUTF8(n.cfg.port.Name)})
		default:
		}
		return
	}
	if n.sess.conn != nil || now.Before(r.next) {
		return
	}
	if now.Sub(r.since) > redialGiveUp {
		g.netGiveUp()
		return
	}
	r.next = now.Add(redialEvery)
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	r.cancel = cancel
	ch, dial, p, dir := make(chan dialResult, 1), n.sess.dial, n.cfg.port, n.cfg.dir
	packs, enh := n.cfg.packDigest(), n.cfg.enh.SimDigest()
	if dial == nil {
		dial = netclient.Dial
	}
	r.dialing = ch
	go func() {
		defer cancel()
		digest, err := netDigest(dir, packs, enh)
		if err != nil {
			ch <- dialResult{err: err}
			return
		}
		c, err := dial(ctx, p.Server, p.Secret)
		ch <- dialResult{conn: c, digest: digest, err: err}
	}()
}

// netGiveUp ends the reconnect: the seat is gone.
func (g *game) netGiveUp() {
	n := g.net
	if r := n.redial; r != nil && r.cancel != nil {
		r.cancel()
	}
	n.redial = nil
	n.cfg.setTicket(nil)
	g.messages.RemoveText(i18n.Text(g.uiRenderer.TextLang(), i18n.NetReconnecting))
	g.netStop(i18n.NetRejoinRefused)
}

// netStop ends the network game for good with a notice.
func (g *game) netStop(k i18n.Key) {
	n := g.net
	if n.stopped {
		return
	}
	n.stopped = true
	n.sess.close(true) // the server need not wait for the seat
	n.cfg.setTicket(nil)
	g.messages.PostText(i18n.Text(g.uiRenderer.TextLang(), k), ui.NeverExpires)
}

// netRejoinable marks the session list's started games this player holds
// a seat in.
func (a *app) netRejoinable(l netproto.LobbyInfo) bool {
	t := a.cfg.port.Rejoin
	return l.Started && t != nil && t.Lobby == l.ID && t.Server == a.cfg.port.Server
}

// startNetRejoin is the start record resent to a rejoining player: its
// World comes with the resync's snapshot (pollNet → finishNetRejoin).
func (a *app) startNetRejoin(m netproto.Msg) {
	a.net.rejoin = &m
}

// finishNetRejoin builds the game from the snapshot.
func (a *app) finishNetRejoin(snap netclient.Snapshot) {
	s, m, t := a.net, *a.net.rejoin, a.cfg.port.Rejoin
	s.rejoin = nil
	fail := func(err error) {
		log.Printf("net: rejoin: %v", err)
		s.close(true)
		a.net = nil
		a.openNetConnect()
		a.menuNotice(a.menu, i18n.StartFailed, nil)
	}
	if t == nil {
		fail(errors.New("no ticket"))
		return
	}
	faction := -1
	for _, h := range m.Humans {
		if h.Slot == t.Slot {
			faction = h.Faction
		}
	}
	if faction < 0 || faction >= len(factionNames) {
		fail(fmt.Errorf("no faction for slot %d", t.Slot))
		return
	}
	env, count, err := a.cfg.snapshotEnv(m.Reference)
	if err != nil {
		fail(err)
		return
	}
	ls, err := netclient.Rejoin(s.conn, snap, env, m.TurnTicks, m.Delay)
	if err != nil {
		fail(err)
		return
	}
	w := ls.World()
	g, err := a.cfg.newGame(w.Savegame(), w, faction, factionNames[faction])
	if err != nil {
		fail(err)
		return
	}
	g.campaign, g.missionID, g.missionCount = 4, uint32(m.Reference), count
	n := &netGame{sess: s, ls: ls, humans: m.Humans, you: t.Slot, host: m.Host, cfg: a.cfg, env: env}
	ls.OnApply = g.netApplied
	g.net = n
	a.net = nil
	a.cur, a.paused, a.menu, a.ui = g, nil, nil, g.uiRenderer
	log.Printf("net: joined as faction %d at tick %d (rejoin %v, resume %v)", faction, w.Tick(), m.Rejoin, m.Resume != nil)
}
