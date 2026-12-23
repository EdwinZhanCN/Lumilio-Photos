package httpapi

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseGateCells(t *testing.T) {
	cases := []struct {
		in   string
		want []Guard
		bad  bool
	}{
		{"Open", nil, false},
		{"Initialized", []Guard{Initialized}, false},
		{"User", []Guard{User}, false},
		{"OptionalUser", []Guard{OptionalUser}, false},
		{"Admin", []Guard{Admin}, false},
		{"AgentEnabled", []Guard{AgentEnabled}, false},
		{"TrustedOrigin", []Guard{TrustedOrigin}, false},
		// Read in handlers, not guards (DESIGN 9.2, amendment 432).
		{"MediaToken", nil, true},
		{"ShareToken", nil, true},
		{"CSRF", nil, true},
		{"User|Initialized", []Guard{User, Initialized}, false},
		{"Initialized|User", []Guard{Initialized, User}, false},
		{"User|Admin|Initialized", []Guard{User, Admin, Initialized}, false},
		{"User|User", nil, true},
		{"Open|User", nil, true},
		{"User|Open", nil, true},
		{"Auth", nil, true},
		{"", nil, true},
		{"User||Admin", nil, true},
	}
	for _, c := range cases {
		got, err := ParseGate(c.in)
		if (err != nil) != c.bad {
			t.Errorf("%q: error %v, want error %v", c.in, err, c.bad)
			continue
		}
		if !c.bad && !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %v, want %v", c.in, got, c.want)
		}
	}
}

// Order is data: the gate keeps the order of the column.
func TestParseGateKeepsOrder(t *testing.T) {
	a, _ := ParseGate("User|Initialized")
	b, _ := ParseGate("Initialized|User")
	if reflect.DeepEqual(a, b) {
		t.Fatal("two orders of one set parsed alike")
	}
}

func TestContractCarriesEveryOperationWithAGate(t *testing.T) {
	ops := contractOpsOf(t)
	if len(ops) != 274 {
		t.Fatalf("%d operations, the contract has 274", len(ops))
	}
	streams := map[string]bool{}
	for _, op := range ops {
		if op.Stream {
			streams[op.Key()] = true
		}
	}
	want := []string{
		"POST /api/v1/agent/chat", "POST /api/v1/agent/chat/resume", "GET /api/v1/assets/batch/operations/stream",
	}
	if len(streams) != len(want) {
		t.Fatalf("stream operations %v", streams)
	}
	for _, k := range want {
		if !streams[k] {
			t.Errorf("%s is not an event stream", k)
		}
	}
}

func TestGateColumnsAreTabSeparatedTriples(t *testing.T) {
	for n, line := range strings.Split(strings.TrimRight(gatesTSV, "\n"), "\n") {
		if strings.Count(line, "\t") != 2 {
			t.Fatalf("gates.tsv line %d: %q", n+1, line)
		}
	}
}
