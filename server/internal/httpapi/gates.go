package httpapi

import (
	"fmt"
	"strings"
)

// Guard is one check that runs in front of a handler (DESIGN 9.2). A gate is
// an ordered list of them; the first that refuses answers.
type Guard string

// The guards of DESIGN 9.2. The old registration's OptionalAuth, Auth and
// AgentAvailable are OptionalUser, User and AgentEnabled.
const (
	Open          Guard = "Open"
	Initialized   Guard = "Initialized"
	User          Guard = "User"
	OptionalUser  Guard = "OptionalUser"
	Admin         Guard = "Admin"
	AgentEnabled  Guard = "AgentEnabled"
	TrustedOrigin Guard = "TrustedOrigin"
)

var knownGuards = map[Guard]bool{
	Open: true, Initialized: true, User: true, OptionalUser: true, Admin: true,
	AgentEnabled: true, TrustedOrigin: true,
}

// ParseGate reads a gate column: guards joined by "|" in the order they run,
// or Open, which is the empty list. A repeated or unknown guard is refused,
// and so is Open beside another guard.
func ParseGate(s string) ([]Guard, error) {
	if s == string(Open) {
		return nil, nil
	}
	var out []Guard
	seen := map[Guard]bool{}
	for _, name := range strings.Split(s, "|") {
		g := Guard(name)
		switch {
		case g == Open:
			return nil, fmt.Errorf("gate %q: Open stands alone", s)
		case !knownGuards[g]:
			return nil, fmt.Errorf("gate %q: unknown guard %q", s, name)
		case seen[g]:
			return nil, fmt.Errorf("gate %q: guard %q is repeated", s, name)
		}
		seen[g] = true
		out = append(out, g)
	}
	return out, nil
}

// parseGates reads gates.tsv: method, path and gate, tab separated.
func parseGates(tsv string) (map[string][]Guard, error) {
	out := map[string][]Guard{}
	for n, line := range strings.Split(tsv, "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			return nil, fmt.Errorf("httpapi: gates.tsv line %d: want method, path and gate", n+1)
		}
		g, err := ParseGate(f[2])
		if err != nil {
			return nil, fmt.Errorf("httpapi: gates.tsv line %d: %w", n+1, err)
		}
		key := f[0] + " " + f[1]
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("httpapi: gates.tsv line %d: %s is listed twice", n+1, key)
		}
		out[key] = g
	}
	return out, nil
}
