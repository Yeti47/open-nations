package sim

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Lockstep invariants of the simulation code, checked on the
// type-checked source of this package:
//
//   - no float a*b ± c the compiler may fuse into FMA (Go fuses on arm64,
//     never on amd64): wrap the product in an explicit conversion;
//   - no range over a map unless reviewed: Go randomises map order, so a
//     loop whose effect depends on it desyncs peers.

// reviewedMapRanges are the map ranges whose result does not depend on
// order, keyed "file: expression".
var reviewedMapRanges = map[string]string{
	"aicontroller.go: w.controllers":   "link/lookup by unique task id; removeKnownCity is a set delete",
	"aicontroller.go: w.waves":         "relinks each wave to its controller",
	"aicontroller.go: w.planners":      "clears the matching controller id",
	"aicontroller.go: w.militaries":    "clears the matching controller id",
	"citydestroy.go: w.controllers":    "removeKnownCity is a set delete",
	"snapshot.go: w.netResult":         "collects the keys, sorted before writing",
	"snapshot.go: cr.c.CustomTraining": "collects the keys, sorted before writing",
	"snapshot.go: p.CustomResearch":    "collects the keys, sorted before writing",
	"dispatch.go: w.carries":           "lookup by unique task id",
	"dispatch.go: w.builds":            "lookup by unique task id",
	"dispatch.go: w.gathers":           "lookup by unique task id",
	"dispatch.go: w.gotos":             "lookup by unique task id",
	"rngtape.go: orig":                 "RNG tape report (tests only)",
	"rngtape.go: mine":                 "RNG tape report (tests only)",
	"savesync.go: w.topMoves":          "buckets are sorted by seq before writing; lookups",
	"savesync.go: w.deadMoves":         "buckets are sorted by seq before writing",
	"savesync.go: loaded":              "counts missing types for the error",
	"savesync.go: m":                   "typeCounts sorts its keys",
	"world.go: w.leaving":              "relinks each leave task's parked task",
}

func TestDeterminismAudit(t *testing.T) {
	fset := token.NewFileSet()
	var files []*ast.File
	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	if _, err := conf.Check("sim", fset, files, info); err != nil {
		t.Fatal(err)
	}
	isFloat := func(e ast.Expr) bool {
		tv, ok := info.Types[e]
		if !ok || tv.Value != nil {
			return false
		}
		b, ok := tv.Type.Underlying().(*types.Basic)
		return ok && b.Info()&types.IsFloat != 0
	}
	isMul := func(e ast.Expr) bool {
		for {
			p, ok := e.(*ast.ParenExpr)
			if !ok {
				break
			}
			e = p.X
		}
		b, ok := e.(*ast.BinaryExpr)
		return ok && b.Op == token.MUL && isFloat(b)
	}
	var fma, maps []string
	seen := map[string]bool{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BinaryExpr:
				if (x.Op == token.ADD || x.Op == token.SUB) && isFloat(x) && (isMul(x.X) || isMul(x.Y)) {
					fma = append(fma, fset.Position(x.Pos()).String()+": "+types.ExprString(x))
				}
			case *ast.AssignStmt:
				if (x.Tok == token.ADD_ASSIGN || x.Tok == token.SUB_ASSIGN) && len(x.Rhs) == 1 && isFloat(x.Rhs[0]) && isMul(x.Rhs[0]) {
					fma = append(fma, fset.Position(x.Pos()).String()+": "+types.ExprString(x.Lhs[0])+" "+x.Tok.String()+" a*b")
				}
			case *ast.RangeStmt:
				if tv, ok := info.Types[x.X]; ok {
					if _, isMap := tv.Type.Underlying().(*types.Map); isMap {
						key := filepath.Base(fset.Position(x.Pos()).Filename) + ": " + types.ExprString(x.X)
						seen[key] = true
						if reviewedMapRanges[key] == "" {
							maps = append(maps, fset.Position(x.Pos()).String()+": range "+types.ExprString(x.X))
						}
					}
				}
			}
			return true
		})
	}
	for _, s := range fma {
		t.Errorf("fusable float expression (wrap the product in a conversion): %s", s)
	}
	for _, s := range maps {
		t.Errorf("unreviewed range over a map (sort it, or add it to reviewedMapRanges with why order cannot matter): %s", s)
	}
	var stale []string
	for k := range reviewedMapRanges {
		file, _, _ := strings.Cut(k, ":")
		if _, err := os.Stat(file); err != nil {
			continue // a file the public export leaves out
		}
		if !seen[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	for _, k := range stale {
		t.Errorf("reviewedMapRanges entry %q matches no range any more", k)
	}
}
