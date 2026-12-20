package ops

import (
	"log/slog"
	"net/netip"
	"strings"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/kernel/cell"
)

// MaxForwardedNoticePeers bounds the peers ForwardedNotices remembers, so a
// stream of peers cannot grow the memory or flood the log.
const MaxForwardedNoticePeers = 64

// forwardedPeers is the value of the notices' cell: the peers already warned
// about, and whether the line that ends the warnings has been written.
type forwardedPeers struct {
	warned map[netip.Addr]struct{}
	full   bool
}

// forwardedNotice is what Note writes for one call.
type forwardedNotice uint8

const (
	noticeNone forwardedNotice = iota // the peer was warned about, or the book is full and said so
	noticeWarn                        // the first time for this peer
	noticeFull                        // the first peer past the bound
)

// ForwardedNotices warns the operator, once per peer in a generation, that a
// peer outside server.proxy.trusted_cidrs sent forwarded headers and that
// they were ignored, with the fix (auth.IgnoredForwardedAdvice). After
// MaxForwardedNoticePeers peers it says once that it stops warning. The book
// is a cell (DESIGN 6.4); the log is written outside it.
type ForwardedNotices struct {
	peers *cell.Cell[forwardedPeers]
	log   *slog.Logger
}

// NewForwardedNotices returns an empty book that writes to log.
func NewForwardedNotices(log *slog.Logger) *ForwardedNotices {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &ForwardedNotices{peers: cell.New(forwardedPeers{warned: map[netip.Addr]struct{}{}}), log: log}
}

// Note records that peer's forwarded headers were ignored and warns the first
// time it is called for that peer.
func (n *ForwardedNotices) Note(peer netip.Addr, headers []string) {
	notice := cell.Do(n.peers, func(p *forwardedPeers) forwardedNotice {
		if _, ok := p.warned[peer]; ok {
			return noticeNone
		}
		if len(p.warned) >= MaxForwardedNoticePeers {
			if p.full {
				return noticeNone
			}
			p.full = true
			return noticeFull
		}
		p.warned[peer] = struct{}{}
		return noticeWarn
	})
	switch notice {
	case noticeWarn:
		n.log.Warn("ignored forwarded headers from a peer that is not a trusted proxy",
			slog.String("peer", peer.String()),
			slog.String("headers", strings.Join(headers, ", ")),
			slog.String("fix", auth.IgnoredForwardedAdvice(peer, headers)))
	case noticeFull:
		n.log.Warn("more peers sent forwarded headers that were ignored; no further peer is logged until the server restarts",
			slog.Int("peers_logged", MaxForwardedNoticePeers))
	case noticeNone:
	}
}
