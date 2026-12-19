package app

import (
	authops "lumilio.dev/server/internal/auth/ops"
	browseops "lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/httpapi"
	peoplehttp "lumilio.dev/server/internal/people/http"
	"lumilio.dev/server/internal/people/ops"
	pipelineops "lumilio.dev/server/internal/pipeline/ops"
)

// The people service unit (manifest batch 29) registers, through huma, the
// thirteen operations of the people: the list, one person and its rename,
// cover, hiding and merge, its faces and their crops, the move and removal of
// a face, its Assets, and the rebuild. Its schema is registered by
// people-core (schema_people.go). It adds, by slot:
//
//	6    people-rebuild-fence   a fence a dead process left is removed (DESIGN
//	                            6.6); the rebuild's progress was in memory
//
// It registers no loop and no delivery: a rebuild is a request, run
// synchronously as the old one was. The crops read the media token through
// the auth service (DESIGN 9.5) and a person's Assets through the gallery's
// service, both provided by earlier wirings. The pipeline's face apply reads
// the rebuilds that ended through the people service, registered once on the
// provided pipeline service before any route or step (RegisterRebuildEnds,
// DESIGN 8.2, amendment 564); either error ends the generation. The read value of the Read
// operations is built from read-only sources only (DESIGN 9.3, amendment 468):
// the request's reader and the Stamper of the generation's Coordinator.
func init() {
	Register(Wiring{Unit: "people-svc", Batch: 29, Wire: wirePeople})
}

func wirePeople(g *Gen) error {
	auth, err := Provided[*authops.Service](g)
	if err != nil {
		return err
	}
	browse, err := Provided[*browseops.Service](g)
	if err != nil {
		return err
	}
	pipeline, err := Provided[*pipelineops.Service](g)
	if err != nil {
		return err
	}
	svc := ops.New(peopleConfig(g))
	if err := Provide(g, svc); err != nil {
		return err
	}
	if err := pipeline.RegisterRebuildEnds(svc); err != nil {
		return err
	}
	if err := g.Step(StepSettle, "people-rebuild-fence", svc.Settle); err != nil {
		return err
	}
	reads := ops.Reads{Stamper: g.Coordinator.Stamper()}
	g.Register(func(api *httpapi.API) {
		peoplehttp.Register(api, peoplehttp.Deps{Reads: reads, Writes: svc, Browse: browse, MediaToken: auth.CheckMediaToken})
	})
	return nil
}

// peopleConfig is the commands' configuration of one generation. The fence
// names its rebuild by an id of the generation's source alone (DESIGN 6.6,
// 8.1, amendment 564).
func peopleConfig(g *Gen) ops.Config {
	return ops.Config{Catalog: ops.NewCatalog(g.Catalog.Reader, g.Foreground), Clock: g.Clock, IDs: g.IDs}
}
