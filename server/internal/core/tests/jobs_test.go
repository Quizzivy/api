package core_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"testing"
)

// kept lists the jobs that method starts through its keep, which runs each
// under a jobs.Keeper, and counts the goroutines it starts in any other way.
func kept(t *testing.T, method string) (started []string, bare int) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "core.go"), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != method {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.GoStmt:
				if pkg, name := calledOn(node.Call); pkg != "keeper" || name != "Keep" {
					bare++
				}
			case *ast.CallExpr:
				if own, ok := node.Fun.(*ast.Ident); ok && own.Name == "keep" {
					started = append(started, jobsIn(node.Args[1])...)
				}
			}
			return true
		})
	}
	return started, bare
}

func jobsIn(body ast.Expr) []string {
	var found []string
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if pkg, name := calledOn(call); pkg == "jobs" {
				found = append(found, name)
			}
		}
		return true
	})
	return found
}

func calledOn(call *ast.CallExpr) (on, name string) {
	fn, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	if ident, ok := fn.X.(*ast.Ident); ok {
		on = ident.Name
	}
	return on, fn.Sel.Name
}

func TestServeStartsNothingThatAPanicCouldStopTheProcessWith(t *testing.T) {
	if started, bare := kept(t, "Serve"); bare != 0 || len(started) == 0 {
		t.Errorf("Serve starts %v under its keeper and %d goroutines outside it, want none outside", started, bare)
	}
}

func TestServeStartsTheDailyPrunes(t *testing.T) {
	started, _ := kept(t, "Serve")
	for _, job := range []string{"PruneRefreshTokens", "PruneNotifications"} {
		if !slices.Contains(started, job) {
			t.Errorf("Serve starts %v, so %s never runs", started, job)
		}
	}
}

func TestServeStartsTheMediaSweepOnceAndOnlyWhileItsSwitchIsOn(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "core.go"), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	starts, guarded := 0, 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != "Serve" {
			continue
		}
		var enclosing []ast.Node
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if n == nil {
				enclosing = enclosing[:len(enclosing)-1]
				return true
			}
			enclosing = append(enclosing, n)
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if pkg, name := calledOn(call); pkg != "jobs" || name != "SweepRetiredMedia" {
				return true
			}
			starts++
			for _, outer := range enclosing {
				if branch, ok := outer.(*ast.IfStmt); ok && mentionsField(branch.Cond, "MediaRetentionSweep") {
					guarded++
				}
			}
			return true
		})
	}
	if starts != 1 || guarded != 1 {
		t.Errorf("Serve starts the media sweep %d times, %d of them under MediaRetentionSweep, want once and guarded", starts, guarded)
	}
}

func mentionsField(expr ast.Expr, name string) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if field, ok := n.(*ast.SelectorExpr); ok && field.Sel.Name == name {
			found = true
		}
		return !found
	})
	return found
}
