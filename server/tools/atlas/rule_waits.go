package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strings"
)

// bounded-waits: a wait on a lease, a barrier, the governor, or SQLite's
// writer ends only when its context does, so a context that never ends
// turns any cycle into a wedge instead of one busy error. The rule follows
// each wait's context argument back to where the context was made: through
// derivations that add no deadline (context.WithValue), local variables,
// and the parameters of module functions, to every static or interface call
// site of the function whose parameter it is. A context made by an
// unbounded root (context.Background) is a finding at the function that
// made it, keyed by that function and the wait, so a helper that forwards
// its caller's context is never blamed for the caller's choice.

// waitOrigin is one place an unbounded context is made, and the functions
// it passes through before it reaches a wait.
type waitOrigin struct {
	body *funcBody
	pos  token.Pos
	root string
	path []string
}

type paramKey struct {
	fn    *types.Func
	index int
}

type boundedWaits struct {
	index     *typedIndex
	unbounded map[string]bool
	inherit   map[string]bool
	params    map[paramKey][]waitOrigin
	active    map[paramKey]bool
	locals    map[*funcBody]map[*types.Var][]ast.Expr
}

func (a *Atlas) boundedWaitsFindings(rule Rule) []Finding {
	config := rule.BoundedWaits
	if (len(config.Waits) == 0 && !config.SQLWrites) || len(config.Unbounded) == 0 || len(config.In) == 0 {
		a.ruleProblem(rule, "bounded_waits needs waits or sql_writes, unbounded, and in")
		return nil
	}
	index := a.typed()
	waits := a.resolveTargets(rule, config.Waits)
	if config.SQLWrites {
		for key, statements := range a.sqlFacts().queries {
			if statementsWrite(statements) {
				waits[key] = true
			}
		}
	}
	w := &boundedWaits{
		index: index, unbounded: a.resolveTargets(rule, config.Unbounded), inherit: a.resolveTargets(rule, config.Inherit),
		params: map[paramKey][]waitOrigin{}, active: map[paramKey]bool{}, locals: map[*funcBody]map[*types.Var][]ast.Expr{},
	}
	seen := map[string]bool{}
	var findings []Finding
	for _, fn := range index.funcs {
		for _, ref := range index.references(fn, fn.body) {
			if ref.call == nil {
				continue
			}
			target, ok := index.matchesTarget(ref.callee, waits)
			if !ok {
				continue
			}
			position := contextParam(ref.callee)
			if position < 0 || position >= len(ref.call.Args) {
				continue
			}
			for _, origin := range w.origins(fn, ref.call.Args[position]) {
				pos, file := index.position(origin.body.pkg, origin.pos)
				if !inScope(config.In, origin.body.pkg.dir, file) || inScope(config.Except, origin.body.pkg.dir, file) {
					continue
				}
				key := origin.body.key + " -> " + target
				if seen[key] {
					continue
				}
				seen[key] = true
				through := ""
				if len(origin.path) > 0 {
					through = " through " + strings.Join(origin.path, " → ")
				}
				findings = append(findings, Finding{Key: key, Where: where(file, pos), Message: fmt.Sprintf(
					"%s passes %s() to %s%s; every wait needs a deadline: pass the caller's request or job context, or bound it with context.WithTimeout",
					origin.body.key, origin.root, target, through)})
			}
		}
	}
	return findings
}

// statementsWrite reports whether any statement of a query inserts,
// updates, or deletes.
func statementsWrite(statements []sqlStatement) bool {
	for _, statement := range statements {
		for _, access := range statement.Accesses {
			if access.Op != "read" {
				return true
			}
		}
	}
	return false
}

// contextParam returns the position of the first context.Context
// parameter of a function, or -1.
func contextParam(fn *types.Func) int {
	signature, _ := fn.Type().(*types.Signature)
	if signature == nil {
		return -1
	}
	params := signature.Params()
	for position := range params.Len() {
		if typeKey(params.At(position).Type()) == "context.Context" {
			if signature.Variadic() && position == params.Len()-1 {
				return -1
			}
			return position
		}
	}
	return -1
}

// origins lists where the context an expression evaluates to was made by
// an unbounded root.
func (w *boundedWaits) origins(body *funcBody, expr ast.Expr) []waitOrigin {
	info := body.pkg.typed.info
	switch typed := ast.Unparen(expr).(type) {
	case *ast.CallExpr:
		ident := calleeIdent(typed.Fun)
		if ident == nil {
			return nil
		}
		callee, ok := info.Uses[ident].(*types.Func)
		if !ok {
			return nil
		}
		key := funcKey(callee)
		switch {
		case w.unbounded[key]:
			return []waitOrigin{{body: body, pos: typed.Pos(), root: key}}
		case w.inherit[key] && len(typed.Args) > 0:
			return w.origins(body, typed.Args[0])
		}
	case *ast.Ident:
		variable, ok := info.Uses[typed].(*types.Var)
		if !ok || variable.IsField() {
			return nil
		}
		if position := paramPosition(body, variable); position >= 0 {
			return w.paramOrigins(body.obj, position)
		}
		var out []waitOrigin
		for _, value := range w.localValues(body)[variable] {
			out = append(out, w.origins(body, value)...)
		}
		return out
	}
	return nil
}

// paramPosition returns the position of variable among the parameters of
// the declared function body, or -1 (a closure parameter, a local, or a
// package variable).
func paramPosition(body *funcBody, variable *types.Var) int {
	if body.obj == nil {
		return -1
	}
	params := body.obj.Type().(*types.Signature).Params()
	for position := range params.Len() {
		if params.At(position) == variable {
			return position
		}
	}
	return -1
}

// paramOrigins follows a context parameter to every call site of its
// function, including calls through a module interface it implements.
func (w *boundedWaits) paramOrigins(fn *types.Func, position int) []waitOrigin {
	key := paramKey{fn: fn.Origin(), index: position}
	if cached, ok := w.params[key]; ok {
		return cached
	}
	if w.active[key] {
		return nil
	}
	w.active[key] = true
	var out []waitOrigin
	for _, site := range w.index.callersOf(key.fn) {
		if position >= len(site.call.Args) || site.call.Ellipsis.IsValid() && position == len(site.call.Args)-1 {
			continue
		}
		for _, origin := range w.origins(site.owner, site.call.Args[position]) {
			origin.path = append([]string{funcKey(key.fn)}, origin.path...)
			out = append(out, origin)
		}
	}
	delete(w.active, key)
	w.params[key] = out
	return out
}

// localValues maps each variable declared in a body to the expressions
// assigned to it. A multi-value assignment from one call maps every
// variable on its left to that call.
func (w *boundedWaits) localValues(body *funcBody) map[*types.Var][]ast.Expr {
	if values, ok := w.locals[body]; ok {
		return values
	}
	info := body.pkg.typed.info
	values := map[*types.Var][]ast.Expr{}
	record := func(lhs ast.Expr, value ast.Expr) {
		ident, ok := ast.Unparen(lhs).(*ast.Ident)
		if !ok {
			return
		}
		variable, _ := info.Defs[ident].(*types.Var)
		if variable == nil {
			variable, _ = info.Uses[ident].(*types.Var)
		}
		if variable != nil {
			values[variable] = append(values[variable], value)
		}
	}
	pair := func(lhs []ast.Expr, rhs []ast.Expr) {
		for position, left := range lhs {
			switch {
			case len(lhs) == len(rhs):
				record(left, rhs[position])
			case len(rhs) == 1:
				record(left, rhs[0])
			}
		}
	}
	ast.Inspect(body.body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.AssignStmt:
			pair(typed.Lhs, typed.Rhs)
		case *ast.ValueSpec:
			names := make([]ast.Expr, len(typed.Names))
			for position, name := range typed.Names {
				names[position] = name
			}
			pair(names, typed.Values)
		}
		return true
	})
	w.locals[body] = values
	return values
}

// sitesOf returns every direct call of a module function.
func (index *typedIndex) sitesOf(fn *types.Func) []callSite {
	if index.callSites == nil {
		index.callSites = map[*types.Func][]callSite{}
		for _, body := range index.funcs {
			info := body.pkg.typed.info
			ast.Inspect(body.body, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok {
					if ident := calleeIdent(call.Fun); ident != nil {
						if callee, ok := info.Uses[ident].(*types.Func); ok {
							index.callSites[callee.Origin()] = append(index.callSites[callee.Origin()], callSite{call: call, owner: body})
						}
					}
				}
				return true
			})
		}
	}
	return index.callSites[fn]
}

// callersOf returns every call that can reach a module function: its
// direct calls and the calls of each module interface method it
// implements.
func (index *typedIndex) callersOf(fn *types.Func) []callSite {
	sites := append([]callSite(nil), index.sitesOf(fn)...)
	if index.interfaceSites == nil {
		index.interfaceSites = map[*types.Func][]callSite{}
		callees := make([]*types.Func, 0, len(index.callSites))
		for callee := range index.callSites {
			callees = append(callees, callee)
		}
		sort.Slice(callees, func(i, j int) bool { return funcKey(callees[i]) < funcKey(callees[j]) })
		for _, callee := range callees {
			if !isInterfaceMethod(callee) {
				continue
			}
			for _, implementation := range index.implementations(callee) {
				index.interfaceSites[implementation] = append(index.interfaceSites[implementation], index.callSites[callee]...)
			}
		}
	}
	return append(sites, index.interfaceSites[fn]...)
}
