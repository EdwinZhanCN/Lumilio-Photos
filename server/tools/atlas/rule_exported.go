package main

import (
	"go/types"
	"sort"
	"strings"
)

// The exported-types budget measure counts a package's exported
// declarations whose types name one of the rule's types: package functions,
// variables, and constants; methods of exported types; exported fields of
// exported structs; exported methods and embedded types of exported
// interfaces; and any other exported type declaration. A mention is found
// through pointers, slices, arrays, maps, channels, function signatures,
// unnamed structs and interfaces, and type arguments, but never inside
// another named type: a type that wraps a listed one is counted where it is
// declared. The measure is what a package's exported API says, so a budget
// with default 0 drives it to none.

// typeMatcher decides which named types a measure counts.
type typeMatcher struct {
	exact    map[string]bool
	packages map[string]bool
	except   map[string]bool
}

// exportedTypesMatcher resolves a rule's types; unresolved entries are rule
// problems when report is set.
func (a *Atlas) exportedTypesMatcher(rule Rule, report bool) typeMatcher {
	index := a.typed()
	matcher := typeMatcher{exact: map[string]bool{}, packages: map[string]bool{}, except: map[string]bool{}}
	add := func(entry string, into map[string]bool, packages map[string]bool) {
		if pkg, ok := strings.CutSuffix(entry, ".*"); ok && packages != nil {
			if index.packages[pkg] == nil {
				if report {
					a.ruleProblem(rule, "types entry %s names no loaded package", entry)
				}
				return
			}
			packages[pkg] = true
			return
		}
		if !index.validTypeKey(entry) {
			if report {
				a.ruleProblem(rule, "type %s does not resolve to a named type", entry)
			}
			return
		}
		into[entry] = true
	}
	for _, entry := range rule.Budgets.Types {
		add(entry, matcher.exact, matcher.packages)
	}
	for _, entry := range rule.Budgets.ExceptTypes {
		add(entry, matcher.except, nil)
	}
	return matcher
}

func (m typeMatcher) matches(obj *types.TypeName) (string, bool) {
	if obj.Pkg() == nil {
		return "", false
	}
	key := obj.Pkg().Path() + "." + obj.Name()
	if m.except[key] {
		return "", false
	}
	return key, m.exact[key] || m.packages[obj.Pkg().Path()]
}

// mention returns the first counted type a type names, or "".
func (m typeMatcher) mention(t types.Type) string {
	switch typed := t.(type) {
	case *types.Alias:
		if key, ok := m.matches(typed.Obj()); ok {
			return key
		}
		return m.mention(types.Unalias(typed))
	case *types.Named:
		if key, ok := m.matches(typed.Obj()); ok {
			return key
		}
		args := typed.TypeArgs()
		for i := 0; args != nil && i < args.Len(); i++ {
			if key := m.mention(args.At(i)); key != "" {
				return key
			}
		}
	case *types.Pointer:
		return m.mention(typed.Elem())
	case *types.Slice:
		return m.mention(typed.Elem())
	case *types.Array:
		return m.mention(typed.Elem())
	case *types.Chan:
		return m.mention(typed.Elem())
	case *types.Map:
		if key := m.mention(typed.Key()); key != "" {
			return key
		}
		return m.mention(typed.Elem())
	case *types.Signature:
		for _, tuple := range []*types.Tuple{typed.Params(), typed.Results()} {
			for i := 0; i < tuple.Len(); i++ {
				if key := m.mention(tuple.At(i).Type()); key != "" {
					return key
				}
			}
		}
	case *types.Struct:
		for i := 0; i < typed.NumFields(); i++ {
			if key := m.mention(typed.Field(i).Type()); key != "" {
				return key
			}
		}
	case *types.Interface:
		for i := 0; i < typed.NumExplicitMethods(); i++ {
			if key := m.mention(typed.ExplicitMethod(i).Type()); key != "" {
				return key
			}
		}
		for i := 0; i < typed.NumEmbeddeds(); i++ {
			if key := m.mention(typed.EmbeddedType(i)); key != "" {
				return key
			}
		}
	}
	return ""
}

// exportedMentions lists the exported declarations of the package in dir
// whose types name a counted type, as "Name" or "Type.Member".
func (a *Atlas) exportedMentions(matcher typeMatcher, dir string) []string {
	module := a.Modules[dir]
	if module == nil {
		return nil
	}
	pkg := a.goPaths[module.ImportPath]
	if pkg == nil || pkg.typed == nil || pkg.typed.types == nil {
		return nil
	}
	var names []string
	scope := pkg.typed.types.Scope()
	for _, name := range scope.Names() {
		obj := scope.Lookup(name)
		if !obj.Exported() {
			continue
		}
		typeName, isType := obj.(*types.TypeName)
		if !isType || typeName.IsAlias() {
			if matcher.mention(obj.Type()) != "" {
				names = append(names, name)
			}
			continue
		}
		named, ok := typeName.Type().(*types.Named)
		if !ok {
			continue
		}
		switch underlying := named.Underlying().(type) {
		case *types.Struct:
			for i := 0; i < underlying.NumFields(); i++ {
				field := underlying.Field(i)
				if field.Exported() && matcher.mention(field.Type()) != "" {
					names = append(names, name+"."+field.Name())
				}
			}
		case *types.Interface:
			for i := 0; i < underlying.NumExplicitMethods(); i++ {
				method := underlying.ExplicitMethod(i)
				if method.Exported() && matcher.mention(method.Type()) != "" {
					names = append(names, name+"."+method.Name())
				}
			}
			for i := 0; i < underlying.NumEmbeddeds(); i++ {
				if key := matcher.mention(underlying.EmbeddedType(i)); key != "" {
					names = append(names, name+" embeds "+key)
				}
			}
		default:
			if matcher.mention(underlying) != "" {
				names = append(names, name)
			}
		}
		for i := 0; i < named.NumMethods(); i++ {
			method := named.Method(i)
			if method.Exported() && matcher.mention(method.Type()) != "" {
				names = append(names, name+"."+method.Name())
			}
		}
	}
	sort.Strings(names)
	return names
}
