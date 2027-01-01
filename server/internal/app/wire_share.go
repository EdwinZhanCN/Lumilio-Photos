package app

import (
	"fmt"

	authops "lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/httpapi"
	sharehttp "lumilio.dev/server/internal/share/http"
	"lumilio.dev/server/internal/share/ops"
	"lumilio.dev/server/internal/statefs"
)

// The share unit (manifest batch 25) registers, through huma (amendment 483),
// the six operations of the owner's share links and the eight public
// operations a share token opens. Its schema is
// registered by schema_share.go (share-core). It owns no delivery, loop or
// startup step: a link is a row that changes only by a request, and an expired
// one is derived from the clock (TTLElapses writes nothing).
//
// The unit's keys are derived from the root secret the auth wiring also loads,
// under scopes of its own, so that a leaked share key cannot forge an auth token
// and the other way round (legacy: sharing.New). The guesses at a link's password
// count against the limiter of sign-in. The service is
// handed to the later wirings with Provide: event-svc mints the token of an Event
// share with Mint and writes the link in its own transaction with
// compose.CreateResolved (amendment 478), and agent-svc registers the pin resolver
// (RegisterPins). The read value of the Read routes is built from read-only
// sources only (DESIGN 9.3, amendment 468).
func init() {
	Register(Wiring{Unit: "share", Batch: 25, Wire: wireShare})
}

func wireShare(g *Gen) error {
	secret, err := statefs.LoadOrCreateSecretKey(g.Config.Auth.SecretKeyFile)
	if err != nil {
		return fmt.Errorf("initialize share link root secret key: %w", err)
	}
	auth, err := Provided[*authops.Service](g)
	if err != nil {
		return err
	}
	keys := ops.KeysOf(secret)
	svc := ops.New(ops.Config{
		Catalog: ops.NewCatalog(g.Foreground),
		Reader:  g.Catalog.Reader,
		Clock:   g.Clock,
		Keys:    keys,
		Limiter: auth.Limiter(),
		Log:     g.Logs.Named("share"),
	})
	reads := ops.NewReads(shareConfig(g, keys))
	if err := Provide(g, svc); err != nil {
		return err
	}
	g.Register(func(api *httpapi.API) { sharehttp.Register(api, reads, svc) })
	return nil
}

// shareConfig is the read operations' configuration of one generation: the
// generation's own parts, the Stamper of its Coordinator included, so a
// handle on a place of a shared Asset carries the sequence its places' read
// was stamped with (DESIGN 11, amendment 530), and the unit's keys.
func shareConfig(g *Gen, keys ops.Keys) ops.ReadsConfig {
	return ops.ReadsConfig{
		Catalog: ops.NewReadCatalog(),
		Clock:   g.Clock,
		Keys:    keys,
		Stamper: g.Coordinator.Stamper(),
		Log:     g.Logs.Named("share"),
	}
}
