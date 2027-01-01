// Package tailscale runs a Tailscale node inside the server process (tsnet):
// it needs no Tailscale app, no TUN device and no privileges, and listens on
// the tailnet alone. It is the one importer of tailscale.com.
//
// The node uploads no logs to Tailscale. Tailscale's own code reads some
// environment variables (TS_AUTHKEY among them); the server sets none.
package tailscale

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"

	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/tsnet"
)

// Node is one node. Start comes first; no method but Start may be called
// unless it succeeded.
type Node struct {
	server *tsnet.Server
	client *local.Client
	// certificate gets the certificate of a name of this node, from the disk
	// while it is valid. A test has no certificate authority and sets its own.
	certificate func(ctx context.Context, domain string) (*tls.Certificate, error)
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
	envknob.SetNoLogsNoSupport()
	c, err := n.server.LocalClient()
	if err != nil {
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
// renewed in the background.
func (n *Node) Certificate(ctx context.Context, domain string) error {
	if _, err := n.certificate(ctx, domain); err != nil {
		return fmt.Errorf("get the certificate of %s: %w", domain, err)
	}
	return nil
}

// Listen listens for HTTPS on the tailnet, at the node's own addresses.
func (n *Node) Listen() (net.Listener, error) {
	l, err := n.server.Listen("tcp", ":443")
	if err != nil {
		return nil, fmt.Errorf("listen on the tailnet: %w", err)
	}
	return tls.NewListener(l, &tls.Config{
		GetCertificate: func(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
			return n.certificate(hi.Context(), hi.ServerName)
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
