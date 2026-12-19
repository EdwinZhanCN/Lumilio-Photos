package app

import (
	"lumilio.dev/server/internal/httpapi"
	musichttp "lumilio.dev/server/internal/music/http"
	"lumilio.dev/server/internal/music/ops"
)

// The music service unit (manifest batch 27) registers, through huma
// (amendment 483), the twenty-seven operations of the signed-in user's music
// library, playlists and playback sessions. Its schema is registered by
// music-core (schema_music.go). It owns no delivery, loop or startup step: a
// track row follows its Asset by the followers of music/store's schema, its
// sync is the metadata apply's (pipeline-svc), and an expired playback session
// is derived from the clock (TTLElapses writes nothing).
//
// The read value of the Read routes is built from read-only sources only
// (DESIGN 9.3, amendment 468); the service holds the foreground writer and
// the generation's reader for the covers it answers a write with.
func init() {
	Register(Wiring{Unit: "music-svc", Batch: 27, Wire: wireMusic})
}

func wireMusic(g *Gen) error {
	svc := ops.New(ops.Config{
		Catalog: ops.NewCatalog(g.Foreground),
		Reader:  g.Catalog.Reader,
		Log:     g.Logs.Named("music"),
	})
	reads := ops.NewReads(ops.ReadsConfig{
		Catalog: ops.NewReadCatalog(),
		Clock:   g.Clock,
		Log:     g.Logs.Named("music"),
	})
	g.Register(func(api *httpapi.API) { musichttp.Register(api, reads, svc) })
	return nil
}
