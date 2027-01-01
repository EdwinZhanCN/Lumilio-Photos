// Package tailscale runs a Tailscale node inside the server process (tsnet):
// it needs no Tailscale app, no TUN device and no privileges, and listens on
// the tailnet alone. It is the one importer of tailscale.com.
//
// The node uploads no logs to Tailscale. In a tailnet whose administrator
// turned network flow logs on, which needs them, it stops.
package tailscale

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/tsnet"
)

// Tailscale reads its switch for logs, and an identity to sign in with, from
// the environment. The server's configuration is its manifest alone, and who
// signs it in is the administrator. Tailscale wants its environment set before
// any goroutine runs.
func init() {
	envknob.SetNoLogsNoSupport()
	for _, name := range []string{"TS_AUTHKEY", "TS_AUTH_KEY", "TS_CLIENT_SECRET", "TS_CLIENT_ID", "TS_ID_TOKEN", "TS_AUDIENCE"} {
		envknob.Setenv(name, "")
	}
}

// Node is one node. Start comes first; no method but Start may be called
// unless it succeeded.
type Node struct {
	server *tsnet.Server
	client *local.Client
	// certificate gets the certificate of a name of this node, from the disk
	// while it is valid. A test has no certificate authority and sets its own.
	certificate func(ctx context.Context, domain string) (*tls.Certificate, error)
	// domain is the name Certificate last got one for.
	domain atomic.Pointer[string]
}

// Status is what a node reports of itself.
type Status struct {
	Backend   string
	SignInURL string
	Domains   []string
	Problems  []string
}

// New makes a node that keeps its identity and certificates in dir, which
// exists and is private, and asks for the name hostname in its tailnet.
func New(dir, hostname string) *Node {
	n := &Node{server: &tsnet.Server{
		Dir: dir, Hostname: hostname,
		// Its lines carry the sign-in link; Status has what matters of them.
		UserLogf: func(string, ...any) {},
	}}
	n.certificate = n.issued
	return n
}

// Start brings the node up without waiting for the network. A node that no
// tailnet knows asks for a sign-in link.
func (n *Node) Start() error {
	c, err := n.server.LocalClient()
	if err != nil {
		// A start that failed half way leaves what it made running, and Close
		// knows nothing of its network engine.
		if sys := n.server.Sys(); sys != nil {
			_ = n.server.Close()
			if engine, ok := sys.Engine.GetOK(); ok {
				engine.Close()
			}
		}
		return fmt.Errorf("start the Tailscale node: %w", err)
	}
	n.client = c
	return nil
}

// Status is the node now.
func (n *Node) Status(ctx context.Context) (Status, error) {
	s, err := n.client.StatusWithoutPeers(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("read the Tailscale node's status: %w", err)
	}
	p, err := n.client.GetPrefs(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("read the Tailscale node's settings: %w", err)
	}
	if !p.WantRunning {
		// A node that gives up over the logs leaves its state as it was.
		s.BackendState = ipn.Stopped.String()
	}
	slices.Sort(s.Health) // it comes in the order of a map
	return Status{Backend: s.BackendState, SignInURL: s.AuthURL, Domains: s.CertDomains, Problems: s.Health}, nil
}

// SignIn asks for a new sign-in link, which Status then has.
func (n *Node) SignIn(ctx context.Context) error {
	if err := n.client.StartLoginInteractive(ctx); err != nil {
		return fmt.Errorf("ask Tailscale for a sign-in link: %w", err)
	}
	return nil
}

// Certificate makes sure that the node has a valid certificate for domain. The
// first one takes the certificate authority some seconds; one near its end is
// renewed in the background. It returns when the one in use ends.
func (n *Node) Certificate(ctx context.Context, domain string) (time.Time, error) {
	c, err := n.certificate(ctx, domain)
	if err != nil {
		return time.Time{}, fmt.Errorf("get the certificate of %s: %w", domain, err)
	}
	n.domain.Store(&domain)
	return c.Leaf.NotAfter, nil
}

// Listen listens for HTTPS on the tailnet, at the node's own addresses and for
// the name that Certificate got one for: asked for another name, Tailscale
// would turn to the certificate authority before it refuses.
func (n *Node) Listen() (net.Listener, error) {
	l, err := n.server.Listen("tcp", ":443")
	if err != nil {
		return nil, fmt.Errorf("listen on the tailnet: %w", err)
	}
	return tls.NewListener(l, &tls.Config{
		GetCertificate: func(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
			domain := n.domain.Load()
			if domain == nil || !strings.EqualFold(hi.ServerName, *domain) {
				return nil, errors.New("no such name on this server")
			}
			return n.certificate(hi.Context(), *domain)
		},
		NextProtos: []string{"h2", "http/1.1"},
	}), nil
}

// Close takes the node off the tailnet. Its identity stays in its directory,
// so the next node of that directory needs no sign-in.
func (n *Node) Close() error { return n.server.Close() }

func (n *Node) issued(ctx context.Context, domain string) (*tls.Certificate, error) {
	certificate, key, err := n.client.CertPair(ctx, domain)
	if err != nil {
		return nil, err
	}
	pair, err := tls.X509KeyPair(certificate, key)
	if err != nil {
		return nil, err
	}
	return &pair, nil
}
