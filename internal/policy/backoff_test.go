package policy_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"
)

const backoffPackage = "internal/backoff"

// ownBackoff says how a file works out for itself how long to wait before it tries
// again, or nothing. It sees a wait that grows only in a file that also waits, so
// that a sum about something else is no concern of it.
func ownBackoff(file *ast.File) []string {
	var found []string

	for _, imp := range file.Imports {
		if path := strings.Trim(imp.Path.Value, `"`); path == "math/rand" || path == "math/rand/v2" {
			found = append(found, "imports "+path)
		}
	}

	waiting := false

	var grows []string

	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.CallExpr:
			waiting = waiting || isWait(node)
		case *ast.CompositeLit:
			if node.Type != nil && selectorMatches(node.Type, "backoff", "Policy") && len(node.Elts) > 0 {
				found = append(found, "has a policy of its own")
			}
		case *ast.AssignStmt:
			if grown := grownBy(node); grown != "" {
				grows = append(grows, "makes "+grown+" grow")
			}
		case *ast.BinaryExpr:
			// 64 << 10 is a size, and base << failures is a wait.
			if _, literal := node.Y.(*ast.BasicLit); node.Op == token.SHL && !literal {
				grows = append(grows, "shifts "+types.ExprString(node.X))
			}
		}

		return true
	})

	if waiting {
		found = append(found, grows...)
	}

	return found
}

// isWait reports whether a call waits: a timer, or the Sleep of a clock.
func isWait(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}

	if strings.EqualFold(selector.Sel.Name, "sleep") {
		return true
	}

	return slices.ContainsFunc(timerCalls, func(name string) bool { return selectorMatches(selector, "time", name) })
}

// grownBy is the variable that an assignment multiplies by something, or "".
func grownBy(assign *ast.AssignStmt) string {
	if assign.Tok == token.MUL_ASSIGN || assign.Tok == token.SHL_ASSIGN {
		return types.ExprString(assign.Lhs[0])
	}

	for index, left := range assign.Lhs {
		if index >= len(assign.Rhs) || assign.Tok != token.ASSIGN {
			break
		}

		name, grown := types.ExprString(left), false

		ast.Inspect(assign.Rhs[index], func(node ast.Node) bool {
			product, ok := node.(*ast.BinaryExpr)
			if ok && (product.Op == token.MUL || product.Op == token.SHL) &&
				(types.ExprString(product.X) == name || types.ExprString(product.Y) == name) {
				grown = true
			}

			return true
		})

		if grown {
			return name
		}
	}

	return ""
}

// TestBackoffHasOneHome keeps the numbers of every policy, and the arithmetic, in
// internal/backoff, so that two parts cannot come to wait differently by accident.
func TestBackoffHasOneHome(t *testing.T) {
	t.Parallel()

	for name, file := range productionFiles(t) {
		if strings.HasPrefix(name, backoffPackage+"/") {
			continue
		}

		for _, problem := range ownBackoff(file.syntax) {
			t.Errorf("%s %s: use a policy of %s, or add one there", name, problem, backoffPackage)
		}
	}
}

// TestBackoffHasOneHomeRefuses proves that the check can fail, on the shapes that
// this code once had, and that it leaves other arithmetic alone.
func TestBackoffHasOneHomeRefuses(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ code, want string }{
		"doubled in place":     {`func f() { for { time.Sleep(wait); wait *= 2 } }`, "makes wait grow"},
		"doubled to a limit":   {`func f() { c.sleep(ctx, wait); wait = min(wait*2, most) }`, "makes wait grow"},
		"doubled in a field":   {`func f() { <-time.After(s.wait); s.wait = 2 * s.wait }`, "makes s.wait grow"},
		"shifted by failures":  {`func f() { time.Sleep(base << failures) }`, "shifts base"},
		"a policy elsewhere":   {`var p = backoff.Policy{Tries: 3}`, "has a policy of its own"},
		"chance":               {`import "math/rand/v2"`, "imports math/rand/v2"},
		"a named policy":       {`func f() { backoff.Sleep(ctx, backoff.Request.Delay(1, 0)) }`, ""},
		"the zero policy":      {`var none = p == (backoff.Policy{})`, ""},
		"a poll":               {`func f() { for { time.Sleep(2 * time.Second) } }`, ""},
		"a size, and a wait":   {`func f() { time.Sleep(wait); size := 64 << 10; area = width * height }`, ""},
		"growth without waits": {`func f() { for { size *= 1024 } }`, ""},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+test.code, 0)
		if err != nil {
			t.Fatal(err)
		}

		if got := strings.Join(ownBackoff(file), ", "); got != test.want {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
	}
}
