package store

import (
	"fmt"

	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
)

// Definitions is the one writer of classifier_definitions (DESIGN 6.3,
// amendment 565 decision 1). Its reads are the two sets the old service read
// (legacy: server/internal/search/indexing/classifier.go:370-382), as two
// static statements.
type Definitions struct{}

// Enabled reads the enabled definitions, built or not, in id order: the set
// a prototype build walks.
func (Definitions) Enabled() db.Read[[]classifier.Definition] {
	return func(q db.Query) ([]classifier.Definition, error) {
		rows, err := enabledDefinitions(q)
		if err != nil {
			return nil, fmt.Errorf("load classifier definitions: %w", err)
		}
		out := make([]classifier.Definition, 0, len(rows))
		for _, r := range rows {
			out = append(out, definition(definitionRow(r)))
		}
		return out, nil
	}
}

// Scored reads the enabled definitions that have a positive prototype, in id
// order: the set an image vector is scored against.
func (Definitions) Scored() db.Read[[]classifier.Definition] {
	return func(q db.Query) ([]classifier.Definition, error) {
		rows, err := scoredDefinitions(q)
		if err != nil {
			return nil, fmt.Errorf("load classifier definitions: %w", err)
		}
		out := make([]classifier.Definition, 0, len(rows))
		for _, r := range rows {
			out = append(out, definition(definitionRow(r)))
		}
		return out, nil
	}
}

// SavePrototypes replaces the prototype columns of definition def: the
// positive and negative prototypes, the model, the positive prototype's
// dimensions, and prototype_built_at and updated_at at tx.Now(). An empty
// negative is NULL. A definition that does not exist is not written and is no
// error: nothing deletes a definition, so a miss is not reachable (legacy:
// savePrototypes, classifier.go:426-446).
func (Definitions) SavePrototypes(def int64, positive, negative db.Vector, model string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		if len(negative) == 0 {
			negative = nil
		}
		dims := int64(len(positive))
		err := savePrototypes(tx, savePrototypesParams{
			PositivePrototype: positive, NegativePrototype: negative,
			PrototypeModel: &model, PrototypeDimensions: &dims,
			BuiltAt: db.TimeOf(tx.Now()), ID: def,
		})
		if err != nil {
			return struct{}{}, fmt.Errorf("save prototypes: %w", err)
		}
		return struct{}{}, nil
	}
}

// definitionRow is a row of either read; the two generated row types have
// the same fields.
type definitionRow enabledDefinitionsRow

func definition(r definitionRow) classifier.Definition {
	d := classifier.Definition{
		ID: r.ID, Slug: r.Slug, DisplayName: r.DisplayName, TagName: r.TagName, Category: r.Category,
		PositivePrompts: append([]string(nil), r.PositivePrompts...),
		NegativePrompts: append([]string(nil), r.NegativePrompts...),
		Threshold:       r.Threshold, Enabled: r.Enabled != 0,
		Positive: r.PositivePrototype, Negative: r.NegativePrototype,
	}
	if r.PrototypeModel != nil {
		d.Model = *r.PrototypeModel
	}
	if r.PrototypeDimensions != nil {
		d.Dimensions = int(*r.PrototypeDimensions)
	}
	return d
}

// Frames reads the stored search vectors the preview scores.
type Frames struct{}

// Active reads every search vector of an active Asset in space that sc sees
// (DESIGN 6.3, INV-07). The preview is the administrator's, whose scope is
// owner.Everyone(), and the old query had no owner filter (legacy:
// classifier.go:298-314), so the route reads every owner's. The invalid scope
// reads nothing. The order is the table's; the ranking is classifier.Rank's.
func (Frames) Active(sc owner.Scope, space int64) db.Read[[]classifier.Frame] {
	return func(q db.Query) ([]classifier.Frame, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return []classifier.Frame{}, nil
		}
		rows, err := previewFrames(q, previewFramesParams{SpaceID: space, OwnerID: arg})
		if err != nil {
			return nil, fmt.Errorf("preview query: %w", err)
		}
		out := make([]classifier.Frame, 0, len(rows))
		for _, r := range rows {
			out = append(out, classifier.Frame{Asset: r.AssetID, Vector: r.Vector})
		}
		return out, nil
	}
}

// ownerArg is the owner filter a statement binds from the scope (DESIGN 6.3,
// INV-07): NULL for Everyone and System, which see every owner, the user's id
// for an Of scope. The invalid scope sees nothing, so ok is false.
func ownerArg(scope owner.Scope) (arg *int64, ok bool) {
	if u, one := scope.User(); one {
		v := int64(u)
		return &v, true
	}
	if scope.IsEveryone() || scope.IsSystem() {
		return nil, true
	}
	return nil, false
}
