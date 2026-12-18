// Package script runs the sim scripts of content packs
// (modding tier 3) in Starlark.
//
// A Program is a pack set's modules, loaded once when the tables are
// built: their top levels register handlers and are then frozen. A Host
// binds a Program to one World with that World's script state (each
// pack's store and generator) and implements sim.ScriptHost.
// [enhancement] sim_scripts
package script

import (
	"fmt"
	"sort"
	"strings"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/Yeti47/open-nations/internal/pack"
	"github.com/Yeti47/open-nations/internal/sim"
)

// StepBudget is the step budget of one handler call or one module's top
// level.
const StepBudget = 1_000_000

// fileOptions are the dialect: while and set on(), recursion off.
var fileOptions = &syntax.FileOptions{Set: true, While: true, TopLevelControl: true}

// eventNames are the on event names.
var eventNames = map[string]sim.ScriptEventKind{
	"unit_created":       sim.ScriptUnitCreated,
	"unit_trained":       sim.ScriptUnitTrained,
	"unit_killed":        sim.ScriptUnitKilled,
	"building_finished":  sim.ScriptBuildingFinished,
	"building_destroyed": sim.ScriptBuildingDestroyed,
	"research_done":      sim.ScriptResearchDone,
	"city_founded":       sim.ScriptCityFounded,
}

// entityEvents are the events with an entity, which object= filters.
var entityEvents = map[sim.ScriptEventKind]bool{
	sim.ScriptUnitCreated: true, sim.ScriptUnitTrained: true, sim.ScriptUnitKilled: true,
	sim.ScriptBuildingFinished: true, sim.ScriptBuildingDestroyed: true,
}

type handler struct {
	pack   string
	fn     starlark.Callable
	filter bool // object= given
	layer  int
	slot   int
	every  int64 // tick handlers
}

// Program is a pack set's loaded scripts.
type Program struct {
	packs    []string // packs with scripts, load order
	handlers [sim.NumScriptEvents][]handler
	checks   []handler
	names    *pack.Names
	messages map[string]map[string][]byte
	sounds   map[string]map[string]int // sound/sounds.yaml named:
}

// thread locals
const (
	localPhase = "phase" // "load", "run", "check"
	localPack  = "pack"
	localHost  = "host"
)

// Load executes the scripts of r (pack order, then lexical file order).
// It returns nil, nil when r has none. An error names file:line.
func Load(r *pack.Result) (*Program, error) {
	if r == nil || len(r.Scripts) == 0 {
		return nil, nil
	}
	p := &Program{names: r.Names(), messages: r.Messages, sounds: r.SoundNames}
	byPack := map[string]map[string]pack.ScriptFile{}
	for _, f := range r.Scripts {
		if byPack[f.Pack] == nil {
			byPack[f.Pack] = map[string]pack.ScriptFile{}
			p.packs = append(p.packs, f.Pack)
		}
		byPack[f.Pack][f.Name] = f
	}
	predeclared := p.builtins()
	for _, id := range p.packs {
		files := byPack[id]
		done := map[string]starlark.StringDict{}
		loading := map[string]bool{}
		var exec func(name string) (starlark.StringDict, error)
		thread := &starlark.Thread{Name: id}
		thread.SetLocal(localPhase, "load")
		thread.SetLocal(localPack, id)
		thread.Print = func(_ *starlark.Thread, msg string) { logf("script %s: %s", id, msg) }
		exec = func(name string) (starlark.StringDict, error) {
			if g, ok := done[name]; ok {
				return g, nil
			}
			f, ok := files[name]
			if !ok {
				return nil, fmt.Errorf("load(%q): no such file in %s/scripts", name, id)
			}
			if loading[name] {
				return nil, fmt.Errorf("load(%q): cycle", name)
			}
			loading[name] = true
			defer delete(loading, name)
			thread.Load = func(_ *starlark.Thread, module string) (starlark.StringDict, error) { return exec(module) }
			g, err := starlark.ExecFileOptions(fileOptions, thread, id+"/scripts/"+name, f.Src, predeclared)
			if err != nil {
				return nil, err
			}
			g.Freeze()
			done[name] = g
			return g, nil
		}
		names := make([]string, 0, len(files))
		for n := range files {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			thread.SetMaxExecutionSteps(thread.ExecutionSteps() + StepBudget)
			if _, err := exec(n); err != nil {
				return nil, loadError(err)
			}
		}
	}
	return p, nil
}

// loadError keeps an evaluation error's backtrace head (file:line: msg).
func loadError(err error) error {
	if ev, ok := err.(*starlark.EvalError); ok {
		return fmt.Errorf("%s", strings.TrimSpace(ev.Backtrace()))
	}
	return err
}

// Packs are the ids of the packs with scripts.
func (p *Program) Packs() []string { return append([]string(nil), p.packs...) }

// register is on()/every()/mission_check() at a module's top level.
func (p *Program) register(t *starlark.Thread, fn string, kind sim.ScriptEventKind, h handler, check bool) error {
	if t.Local(localPhase) != "load" {
		return fmt.Errorf("%s: only at a module's top level", fn)
	}
	h.pack = t.Local(localPack).(string)
	if check {
		p.checks = append(p.checks, h)
		return nil
	}
	p.handlers[kind] = append(p.handlers[kind], h)
	return nil
}
