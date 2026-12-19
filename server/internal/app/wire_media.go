package app

import (
	authops "lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/httpapi"
	mediahttp "lumilio.dev/server/internal/media/http"
	"lumilio.dev/server/internal/media/ops"
)

// The media unit (manifest batch 24) registers, through huma (amendment 483),
// the ten operations that serve an
// Asset's bytes: GET and HEAD of the original, the thumbnail, the web video and
// the web audio, the export, and the archive of originals. It owns no table, so
// it registers no schema, and no delivery, loop or startup step: every route
// reads the generation's catalog through the request's own reader and opens
// files through the request's own repofs.Reads (DESIGN 9.3, 9.5). It changes
// nothing, so it has a read value and no writer (amendment 468).
//
// The one thing the read value holds beyond the store seam is the check of a
// media token, the method value CheckMediaToken of the auth service auth-svc
// provided (amendments 454, 474): it reads the user on the request's own
// reader and answers the token's claims, whose role is the admin right, as the
// old server's (DESIGN 9.2, 9.5).
func init() {
	Register(Wiring{Unit: "media", Batch: 24, Wire: wireMedia})
}

func wireMedia(g *Gen) error {
	auth, err := Provided[*authops.Service](g)
	if err != nil {
		return err
	}
	reads := ops.NewReads(mediaConfig(g, auth))
	g.Register(func(api *httpapi.API) { mediahttp.Register(api, reads) })
	return nil
}

// mediaConfig is the read operations' configuration of one generation: the
// generation's own parts, the Stamper of its Coordinator included, so a
// handle on an Asset's place carries the sequence its places' read was
// stamped with (DESIGN 11, amendment 530), and the media token check of the
// auth service.
func mediaConfig(g *Gen, auth *authops.Service) ops.ReadsConfig {
	return ops.ReadsConfig{
		Catalog:    ops.NewReadCatalog(),
		Clock:      g.Clock,
		Stamper:    g.Coordinator.Stamper(),
		MediaToken: auth.CheckMediaToken,
		Log:        g.Logs.Named("media"),
	}
}
