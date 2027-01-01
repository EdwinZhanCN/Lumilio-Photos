// Package tailnet is the domain of the server's own Tailscale node: what its
// state means for the administrator who turned it on. The node gives the
// server an https://….ts.net address that the devices of the administrator's
// tailnet reach, beside the listener of the manifest and independent of it.
package tailnet

// State is where the node stands between the switch and the address.
type State string

const (
	// Off: the switch is off. What was open over the tailnet ends.
	Off State = "off"
	// Starting: the node is connecting, or getting its certificate.
	Starting State = "starting"
	// NeedsSignIn: someone has to open Status.SignInURL and add the server to
	// a tailnet, for the first time or because its key expired.
	NeedsSignIn State = "needs_sign_in"
	// NeedsApproval: the tailnet asks its administrator to approve devices.
	NeedsApproval State = "needs_approval"
	// NeedsHTTPS: the tailnet has MagicDNS or HTTPS certificates turned off.
	NeedsHTTPS State = "needs_https"
	// On: the server answers at Status.URL.
	On State = "on"
	// Failed: the node stopped with an error, which the log has. It is tried
	// again.
	Failed State = "failed"
)

// Status is what the administrator is told.
type Status struct {
	State State
	// SignInURL is set in NeedsSignIn. Whoever opens it decides which tailnet
	// the server joins, so it goes to administrators only and never to the
	// server's log.
	SignInURL string
	// URL is set in On.
	URL string
}

// The backend states of a Tailscale node that Assess tells apart.
const (
	BackendNeedsLogin   = "NeedsLogin"
	BackendNeedsMachine = "NeedsMachineAuth"
	// BackendStopped is a node that does not want to run, which the server
	// never tells one: it gave up by itself, because its tailnet has network
	// flow logs on and the server sends no logs.
	BackendStopped = "Stopped"
	BackendRunning = "Running"
)

// Node is what a running node reports of itself.
type Node struct {
	// Backend is its state, as Tailscale names it.
	Backend string
	// SignInURL is empty until the node has asked for one.
	SignInURL string
	// Domains are the names it can have a certificate for.
	Domains []string
	// Problems are Tailscale's own words on what is wrong, for the log, in an
	// order that does not change while they do not.
	Problems []string
}

// Domain is the name the node is served at; empty while it has none.
func (n Node) Domain() string {
	if n.Backend != BackendRunning || len(n.Domains) == 0 {
		return ""
	}
	return n.Domains[0]
}

// Assess is the status of a node; serving says the server answers on it.
func Assess(n Node, serving bool) Status {
	switch {
	case n.Backend == BackendNeedsLogin && n.SignInURL != "":
		return Status{State: NeedsSignIn, SignInURL: n.SignInURL}
	case n.Backend == BackendNeedsMachine:
		return Status{State: NeedsApproval}
	case n.Backend == BackendRunning && n.Domain() == "":
		return Status{State: NeedsHTTPS}
	case n.Backend == BackendRunning && serving:
		return Status{State: On, URL: "https://" + n.Domain()}
	}
	return Status{State: Starting}
}
