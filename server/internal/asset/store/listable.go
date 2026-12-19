package store

import "strings"

// Listable is the one SQL fragment that says whether a media item has joined
// the library (INV-14, I-7): the Server has read its primary Asset's metadata
// or the first read has failed. primaryAsset is the SQL expression of the
// primary Asset id (for example "mi.primary_asset_id"). Both facts only grow
// (an applied version never falls, a failure row is never deleted), so a
// reprocess or a retry never hides an item already shown.
//
// TODO(port): the fragment is exercised against the real pipeline tables only
// when pipeline-core exists; here its test gives the same facts as common table
// expressions of the same names.
//
// It is a boolean expression over tables of the pipeline unit, which is built
// after this one; it names them in text only, and every list that embeds it is
// built after both (a convention, DESIGN 10, amendment 255).
func Listable(primaryAsset string) string {
	return strings.ReplaceAll(`(
		EXISTS (
			SELECT 1 FROM asset_pipeline_state analyzed
			WHERE analyzed.asset_id = @primary
			  AND analyzed.stage = 'analyze'
			  AND (analyzed.applied_version > 0 OR analyzed.terminal_error IS NOT NULL)
		)
		OR EXISTS (
			SELECT 1 FROM asset_pipeline_failures failed
			WHERE failed.asset_id = @primary
			  AND failed.stage = 'analyze'
		)
	)`, "@primary", primaryAsset)
}

// ListedWhere is the predicate of a list or a count over media items: an item
// is listed when it is listable or when its primary Asset is not active
// (Missing and Trash are views of their own and are not held back). primary and
// lifecycle are the SQL expressions of the primary Asset id and of that
// Asset's lifecycle state (legacy: `facts.listable = 1 OR pa.lifecycle_state <> 'active'`).
func ListedWhere(primaryAsset, lifecycle string) string {
	return "(" + Listable(primaryAsset) + " OR " + lifecycle + " <> 'active')"
}
