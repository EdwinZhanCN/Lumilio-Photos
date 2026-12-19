// Package people is the pure side of the people unit: the state tables of the
// machines person-cluster, face-cluster-membership and people-rebuild (DESIGN
// 5), the values the rows hold, and the decisions that choose among the
// outcomes of a cell. A face is a detected face of an Asset, a person is a
// cluster of faces of one owner. The rows live in the tables of people/store
// and are written only by its types (DESIGN 6.3). The behaviour is the old
// server's (legacy: server/internal/people).
package people

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// Constants of the old recognition (service.go:28-32, recognition.go:27-32).
const (
	// MinScore is the lowest detection confidence a face may have to be
	// clustered.
	MinScore = float32(0.70)
	// MaxDistance is the largest cosine distance of two faces that are
	// neighbours.
	MaxDistance = 0.50
	// MinFaces is the neighbour count (itself included) of a core face.
	MinFaces = 3
	// NeighborLimit bounds the neighbours a plan keeps per face.
	NeighborLimit = 16
	// RecentLimit bounds the faces inserted after a plan that its transaction
	// re-reads.
	RecentLimit = 128
	// MatchIoU is how much a re-detected face must overlap a manually
	// assigned one to inherit the assignment (carryover.go:16, INV-25).
	MatchIoU = 0.5

	// The page bounds of the old handlers (api/people/people.go:217 and :482;
	// openapi.json GET /people and GET /people/{id}/faces): a limit below 1
	// is the default, one above the maximum is the maximum.
	PeoplePageDefault = 24
	PeoplePageMax     = 100
	FacesPageDefault  = 60
	FacesPageMax      = 200
)

// ClusterID is face_clusters.cluster_id, the person id of the contract.
type ClusterID int64

// FaceID is face_items.id, the face id of the contract. It is never reused.
type FaceID int64

// Refusals of the unit that are not cells of a table. A store returns them
// (or a *table.Refusal of a table) and writes nothing.
var (
	// ErrNotFound is a person or face that does not exist for the scope, the
	// same answer for another owner's row (legacy: sql.ErrNoRows, 404).
	ErrNotFound = errors.New("people: person or face not found")
	// ErrInvalid is a value outside what the request may carry (400).
	ErrInvalid = errors.New("people: invalid request")
	// ErrCrossOwner is a correction that would make a person whose faces
	// belong to different owners (legacy: ErrCrossOwner, 400).
	ErrCrossOwner = fmt.Errorf("%w: people belong to different owners", ErrInvalid)
	// ErrMergeNoSource is a merge whose source list holds, once the target
	// and repeats are dropped, no person.
	//
	// BUG(port): the old service answered a plain error here that no handler
	// mapped, a 500 (service.go:785-787, people.go:603-610). It is a typed
	// refusal of its own, not ErrInvalid, so the caller chooses its answer.
	ErrMergeNoSource = errors.New("people: merge requires at least one source person")
	// ErrNoActiveLocation is a face result for an Asset with no active
	// occurrence (trashed, say): there is no Repository to hold its crops.
	//
	// BUG(port): the old service answered a plain error here that no handler
	// mapped, a 500 (service.go:239, :417-420, "asset has no active
	// location"). It is a typed refusal of its own, not ErrInvalid.
	ErrNoActiveLocation = errors.New("people: asset has no active location")
	// ErrRebuildRunning refuses an apply of face results while a people
	// rebuild holds the fence (DESIGN 6.6): the delivery is snoozed.
	ErrRebuildRunning = errors.New("people: a people rebuild is running")
	// ErrConflict refuses a second rebuild that overlaps a running one (409;
	// the resolved cells of people-rebuild).
	ErrConflict = errors.New("people: a people rebuild is already running")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a programming error of the caller, never a user's refusal.
	ErrTarget = errors.New("people: the cell does not take that state")
)

// Person is a face cluster as the contract serves it.
type Person struct {
	ID          ClusterID
	Owner       owner.UserID
	Name        *string // nil when unnamed or blank
	IsConfirmed bool
	IsHidden    bool
	HiddenAt    *time.Time
	MemberCount int64
	AssetCount  int64
	// CoverFace is the face whose crop is the cover, 0 for none.
	CoverFace           FaceID
	RepresentativeAsset id.ID // the zero id for none
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// State is the state of the machine person-cluster the person is in.
func (p Person) State() PersonState { return PersonOf(true, p.IsConfirmed, p.IsHidden) }

// PersonFace is a face of a person without its vector, box or attributes.
type PersonFace struct {
	ID               FaceID
	Asset            id.ID
	Confidence       float64
	IsRepresentative bool
	IsManual         bool
	HasCrop          bool
	Filename         string
	TakenTime        *time.Time
	UploadTime       *time.Time
}

// Crop names the artifact of one face crop.
type Crop struct {
	Fence   string
	Version string
	Name    string
}

// Fence is the catalog row that refuses face-result applies during a rebuild:
// it names the rebuild that set it by the rebuild's id alone, a fresh value of
// the generation's id.Source (DESIGN 6.6, amendments 012, 013, 564; a run
// generation has no number, 8.1).
type Fence struct {
	Rebuild id.ID
}

// Box is a face rectangle by its top-left and bottom-right corners.
type Box struct{ X1, Y1, X2, Y2 float32 }

// Width is the horizontal extent.
func (b Box) Width() float32 { return b.X2 - b.X1 }

// Height is the vertical extent.
func (b Box) Height() float32 { return b.Y2 - b.Y1 }

// Area is the area.
func (b Box) Area() float32 { return b.Width() * b.Height() }

// Valid reports a box of finite corners and positive area.
func (b Box) Valid() bool {
	for _, c := range []float32{b.X1, b.Y1, b.X2, b.Y2} {
		if math.IsNaN(float64(c)) || math.IsInf(float64(c), 0) {
			return false
		}
	}
	return b.X2 > b.X1 && b.Y2 > b.Y1
}

// JSON is the stored form of a box, the one the old server wrote and the web
// client reads: origin and size (face_types.go SerializeToJSON).
func (b Box) JSON() db.JSON {
	raw, _ := json.Marshal(map[string]float32{"x": b.X1, "y": b.Y1, "width": b.Width(), "height": b.Height()}) // floats always encode
	return raw
}

// ParseBox reads a stored box: origin and size, or corners.
//
// The old carry-over read the stored origin-and-size box with the corner keys
// (carryover.go:33, face_types.go:10-15), so every stored box read as all
// zeros and it never carried an assignment over. This server holds INV-25 as
// stated: both spellings are read here, so a carry-over happens (amendment
// 439, DESIGN 14, migration/QUESTIONS.md D).
func ParseBox(raw []byte) (Box, bool) {
	var m map[string]*float32
	if json.Unmarshal(raw, &m) != nil {
		return Box{}, false
	}
	all := func(keys ...string) bool {
		for _, k := range keys {
			if m[k] == nil {
				return false
			}
		}
		return true
	}
	switch {
	case all("x1", "y1", "x2", "y2"):
		return Box{*m["x1"], *m["y1"], *m["x2"], *m["y2"]}, true
	case all("x", "y", "width", "height"):
		return Box{*m["x"], *m["y"], *m["x"] + *m["width"], *m["y"] + *m["height"]}, true
	}
	return Box{}, false
}

// Size is the face_size column of a box: its area truncated to an int32
// (service.go:317).
func (b Box) Size() int64 { return int64(int32(b.Area())) }

// LargestFace is the index of the face with the largest area among boxes, the
// first on a tie, 0 when none has a valid box (service.go:332-352).
func LargestFace(boxes []Box) int {
	best, bestArea := 0, float32(-1)
	for i, b := range boxes {
		if !b.Valid() {
			continue
		}
		if a := b.Area(); a > bestArea {
			best, bestArea = i, a
		}
	}
	return best
}

// IoU is the intersection over union of two boxes (carryover.go:44).
func IoU(a, b Box) float64 {
	width := min(a.X2, b.X2) - max(a.X1, b.X1)
	height := min(a.Y2, b.Y2) - max(a.Y1, b.Y1)
	if width <= 0 || height <= 0 {
		return 0
	}
	intersection := float64(width) * float64(height)
	union := float64(a.Area()) + float64(b.Area()) - intersection
	if union <= 0 {
		return 0
	}
	return intersection / union
}

// Assignment is a user's person assignment on a face that a re-detection is
// about to replace.
type Assignment struct {
	Cluster ClusterID
	Box     Box
}

// Carry is one assignment placed on a re-detected face: Face indexes the new
// faces.
type Carry struct {
	Assignment int
	Face       int
	Cluster    ClusterID
	IoU        float64
	// Manual is IoU >= MatchIoU: the face stays a manual member. Below it the
	// face joins the person as an automatic member whose score is the IoU.
	Manual bool
}

// Score is the similarity and confidence the carried membership gets: 1 when
// manual, the IoU otherwise.
func (c Carry) Score() float64 {
	if c.Manual {
		return 1
	}
	return c.IoU
}

// CarryOver pairs a user's assignments with the faces a re-detection produced
// (INV-25, carryover.go:67-110). Each assignment goes to the face it overlaps
// most; a face takes at most one assignment; the best-overlapping pairs come
// first, ties in the order of assignment then face. faces[i] is nil-valid
// through ok[i]: a face whose box could not be read takes none.
func CarryOver(assignments []Assignment, faces []Box, ok []bool) []Carry {
	var cands []Carry
	for a, as := range assignments {
		for f, box := range faces {
			if f < len(ok) && !ok[f] {
				continue
			}
			if iou := IoU(as.Box, box); iou > 0 {
				cands = append(cands, Carry{Assignment: a, Face: f, Cluster: as.Cluster, IoU: iou, Manual: iou >= MatchIoU})
			}
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].IoU > cands[j].IoU })
	usedFace := map[int]bool{}
	placed := map[int]bool{}
	var out []Carry
	for _, c := range cands {
		if usedFace[c.Face] || placed[c.Assignment] {
			continue
		}
		usedFace[c.Face], placed[c.Assignment] = true, true
		out = append(out, c)
	}
	return out
}

// CosDistance is the old vec1_cos_distance: 1 - dot/sqrt(|a|^2|b|^2), and 1
// when either vector is zero or the lengths differ (DESIGN 4, amendment 415).
func CosDistance(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 1
	}
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return 1
	}
	return 1 - dot/math.Sqrt(na*nb)
}

// Similarity is 1 - CosDistance, the number a neighbour read ranks by.
func Similarity(a, b []float32) float64 { return 1 - CosDistance(a, b) }

// CosineSimilarity is the similarity of two plan nodes, clamped to [0, 1]
// (clustering.go:302).
func CosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	return math.Max(0, math.Min(1, Similarity(a, b)))
}

// ClampSimilarity clamps a stored similarity to [0, 1].
func ClampSimilarity(v float32) float32 {
	return max(0, min(1, v))
}

// Clamp01 clamps a score to [0, 1], the range the memberships' columns accept.
func Clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// IsCandidate reports a face that may be clustered: it has an embedding and
// its confidence reaches MinScore (service.go:556).
func IsCandidate(embedding []float32, confidence float64) bool {
	return len(embedding) > 0 && confidence >= float64(MinScore)
}

// NormalizeName is the name a person is served under: trimmed, nil when blank.
func NormalizeName(name *string) *string {
	if name == nil {
		return nil
	}
	t := strings.TrimSpace(*name)
	if t == "" {
		return nil
	}
	return &t
}

// Candidate is a face compared when a representative is chosen.
type Candidate struct {
	ID      FaceID
	Primary bool
	Conf    float64
	Size    int64
}

// BetterRepresentative orders two member faces as the old refresh did:
// primary first, then higher confidence, then larger size, then lower id
// (service.go:496-520).
func BetterRepresentative(a, b Candidate) bool {
	if a.Primary != b.Primary {
		return a.Primary
	}
	if a.Conf != b.Conf {
		return a.Conf > b.Conf
	}
	if a.Size != b.Size {
		return a.Size > b.Size
	}
	return a.ID < b.ID
}

// MergeSet is the sources of a merge once the target and repeats are dropped,
// in the order given (service.go:777-795).
func MergeSet(target ClusterID, ids []ClusterID) []ClusterID {
	seen := map[ClusterID]bool{target: true}
	var out []ClusterID
	for _, c := range ids {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// UniqueClusters is ids sorted ascending without repeats.
func UniqueClusters(ids []ClusterID) []ClusterID {
	seen := map[ClusterID]bool{}
	out := make([]ClusterID, 0, len(ids))
	for _, c := range ids {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// take is the one place a decision reads a cell.
//
//   - the cell has want as an outcome: (want, nil).
//   - the cell refuses and want is not an outcome: the refusal.
//   - the cell takes the event and leaves the state as it is and want is not
//     an outcome: the event is ignored, (from, nil).
//   - otherwise the caller asked for a state the cell does not take: ErrTarget.
func take[S, E comparable](t *table.Table[S, E], from S, ev E, want S) (S, error) {
	outs, refusal := t.Step(from, ev)
	stays := false
	for _, o := range outs {
		if o.Kind == table.To {
			if o.State == want {
				return want, nil
			}
			stays = stays || o.State == from
		}
	}
	if refusal != nil {
		return from, refusal
	}
	if stays {
		return from, nil
	}
	return from, fmt.Errorf("%w: %s x %v, wanted %v", ErrTarget, fmt.Sprint(from), ev, want)
}
