package tailnet

import "testing"

func TestAssess(t *testing.T) {
	domains := []string{"lumilio.tail1234.ts.net", "other.ts.net"}
	for name, c := range map[string]struct {
		node    Node
		serving bool
		want    Status
	}{
		"just started":           {Node{Backend: "NoState"}, false, Status{State: Starting}},
		"asking for a link":      {Node{Backend: BackendNeedsLogin}, false, Status{State: Starting}},
		"a link":                 {Node{Backend: BackendNeedsLogin, SignInURL: "https://l/a/1"}, false, Status{State: NeedsSignIn, SignInURL: "https://l/a/1"}},
		"key expired in service": {Node{Backend: BackendNeedsLogin, SignInURL: "https://l/a/2"}, true, Status{State: NeedsSignIn, SignInURL: "https://l/a/2"}},
		"approval":               {Node{Backend: BackendNeedsMachine}, false, Status{State: NeedsApproval}},
		"connecting":             {Node{Backend: "Starting", Domains: domains}, true, Status{State: Starting}},
		"no certificates":        {Node{Backend: BackendRunning}, false, Status{State: NeedsHTTPS}},
		"certificate pending":    {Node{Backend: BackendRunning, Domains: domains}, false, Status{State: Starting}},
		"on":                     {Node{Backend: BackendRunning, Domains: domains, SignInURL: "https://l/a/1"}, true, Status{State: On, URL: "https://lumilio.tail1234.ts.net"}},
	} {
		if got := Assess(c.node, c.serving); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
