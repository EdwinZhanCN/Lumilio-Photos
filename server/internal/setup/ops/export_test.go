package ops

import "lumilio.dev/server/internal/journal"

// DecideAdoptForTest names the verdict of decideAdopt for the table test.
func DecideAdoptForTest(rowFound, pathEqual, markerValid, markerOf bool) string {
	switch decideAdopt(adoptFacts{RowFound: rowFound, PathEqual: pathEqual, MarkerValid: markerValid, MarkerOf: markerOf}).Verdict {
	case journal.Finished:
		return "completed"
	case journal.RollBack:
		return "rolled back"
	case journal.CannotDecide:
		return "stays"
	case journal.RollForward:
		return "rolls forward"
	}
	return "other"
}
