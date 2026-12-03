package main

import (
	"fmt"
	"slices"
	"strings"
)

// A leaf_imports rule confines what a low package may import to leaves: modules
// whose imports, followed as far as they go, stay in the leaf's own group and
// the rule's base groups. A leaf can never reach the importer back, so the
// importer may name a type a higher group owns without depending on that
// group's code. The group_uses rule accepts such an import undeclared; this
// rule reports every import in scope that is not a leaf.

// leafEscape reports whether a module is a leaf for the base groups. For a
// module that is not, it returns the import chain from the module to the
// first module outside its group and the base groups.
func (a *Atlas) leafEscape(id string, base []string) []string {
	start := a.Modules[id]
	if start == nil {
		return nil
	}
	parent := map[string]string{id: ""}
	queue := []string{id}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		module := a.Modules[current]
		if module.Group != start.Group && !slices.Contains(base, module.Group) {
			var chain []string
			for at := current; at != ""; at = parent[at] {
				chain = append([]string{at}, chain...)
			}
			return chain
		}
		for _, target := range module.Imports {
			if _, seen := parent[target]; seen || a.Modules[target] == nil {
				continue
			}
			parent[target] = current
			queue = append(queue, target)
		}
	}
	return nil
}

// leafImportAccepted reports whether a leaf_imports rule scopes the importer
// and the imported module is a leaf for that rule.
func (a *Atlas) leafImportAccepted(from, to string) bool {
	for _, rule := range a.Config.Rules {
		if rule.LeafImports == nil || !inScope(rule.LeafImports.From, from, "") {
			continue
		}
		if a.leafEscape(to, rule.LeafImports.Base) == nil {
			return true
		}
	}
	return false
}

func (a *Atlas) leafImportsFindings(rule Rule) []Finding {
	config := rule.LeafImports
	if len(config.From) == 0 {
		a.ruleProblem(rule, "leaf_imports needs from")
		return nil
	}
	for _, group := range config.Base {
		if a.groupByID[group] == nil {
			a.ruleProblem(rule, "leaf_imports base names unknown group %s", group)
		}
	}
	var findings []Finding
	for _, pkg := range a.goPackages {
		module := a.Modules[pkg.dir]
		if module == nil || !inScope(config.From, pkg.dir, "") {
			continue
		}
		for _, target := range module.Imports {
			chain := a.leafEscape(target, config.Base)
			if chain == nil {
				continue
			}
			last := a.Modules[chain[len(chain)-1]]
			findings = append(findings, Finding{
				Key:   pkg.dir + " imports " + target,
				Where: pkg.dir,
				Message: fmt.Sprintf("imports %s, which is not a leaf: it reaches %s (group %s) through %s; import only leaves, which reach nothing beyond their own group%s",
					target, last.ID, last.Group, strings.Join(chain, " -> "), baseList(config.Base)),
			})
		}
	}
	return findings
}

func baseList(base []string) string {
	if len(base) == 0 {
		return ""
	}
	return " and " + strings.Join(base, ", ")
}
