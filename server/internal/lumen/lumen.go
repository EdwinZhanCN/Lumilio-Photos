// Package lumen is the domain of the inference node integration: the Photos
// ML tasks and the Home Native contract each one runs, the diagnostic view of
// discovery (the aggregate state, the backends, the nodes), how a node is
// classified and counted, and the results and the one image type a request carries
// (the Client interface and its Disabled implementation are lumen/ops: a call takes a
// wait.Deadline, which a pure package cannot name).
// It imports no SDK: only lumen/ops does (INV-76), so the rules here are
// checked without a node.
//
// legacy: server/internal/lumen/service.go, server/internal/api/system/capabilities.go.
package lumen

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

// Photos ML tasks, as the capabilities API names them.
const (
	TaskSemanticImageEmbed = "semantic_image_embed"
	TaskSemanticTextEmbed  = "semantic_text_embed"
	TaskSpeciesClassify    = "bioclip_classify"
	TaskOCR                = "ocr"
	TaskFaceRecognition    = "face_recognition"
)

// Tasks lists every Photos ML task, in the order OfferingTask tries them.
var Tasks = []string{
	TaskSemanticImageEmbed, TaskSemanticTextEmbed, TaskSpeciesClassify,
	TaskOCR, TaskFaceRecognition,
}

// The Home Native contracts and the offering attributes Photos selects on.
// lumen/ops checks them against the SDK's own constants.
const (
	ContractEmbedText     = "hn.embed.text/1"
	ContractEmbedImage    = "hn.embed.image/1"
	ContractClassifyImage = "hn.classify.image/1"
	ContractFaceRecognize = "hn.face.recognize/1"
	ContractOCR           = "hn.ocr/1"

	AttrEmbeddingSpace = "embedding.space"
	AttrClassifyDomain = "classify.domain"

	// SpeciesClassifyDomain is the classify.domain whose labels Photos stores
	// as species predictions.
	SpeciesClassifyDomain = "species"
	// AestheticScoreName is the image-embedding score Photos stores as the
	// asset's aesthetic score.
	AestheticScoreName = "aesthetic"
)

// Selector is the contract and the attributes an offering must carry to serve a task.
type Selector struct {
	Contract   string
	Attributes map[string]string
}

// TaskSelector is the selector of a task named by one of the Task constants.
func TaskSelector(task string) (Selector, bool) {
	switch task {
	case TaskSemanticImageEmbed:
		return Selector{Contract: ContractEmbedImage}, true
	case TaskSemanticTextEmbed:
		return Selector{Contract: ContractEmbedText}, true
	case TaskSpeciesClassify:
		return Selector{Contract: ContractClassifyImage, Attributes: map[string]string{AttrClassifyDomain: SpeciesClassifyDomain}}, true
	case TaskOCR:
		return Selector{Contract: ContractOCR}, true
	case TaskFaceRecognition:
		return Selector{Contract: ContractFaceRecognize}, true
	}
	return Selector{}, false
}

// OfferingTask names the Photos task an offering serves, or "" when Photos
// does not use the offering (legacy: OfferingTask).
func OfferingTask(contract string, attributes map[string]string) string {
	for _, name := range Tasks {
		sel, _ := TaskSelector(name)
		if contract != sel.Contract {
			continue
		}
		matches := true
		for k, v := range sel.Attributes {
			if attributes[k] != v {
				matches = false
				break
			}
		}
		if matches {
			return name
		}
	}
	return ""
}

// State is the state of one discovery source, and of the aggregate (the states
// of the machine lumen-discovery-backend).
type State string

// States of lumen-discovery-backend. StateNone is no source: the row the two
// creates, E1 and E11, are stepped from (amendment 512); no source reports it.
const (
	StateNone     State = "(none)"
	StateDisabled State = "disabled"
	StateStarting State = "starting"
	StateHealthy  State = "healthy"
	StateDegraded State = "degraded"
)

// Fold folds the states of the discovery sources into one: degraded wins over
// starting, which wins over healthy; no source, or only a state this fold does
// not know, is disabled (legacy: discoveryState, which has no default branch).
func Fold(states []State) State {
	out := StateDisabled
	for _, s := range states {
		switch s {
		case StateDegraded:
			out = StateDegraded
		case StateStarting:
			if out != StateDegraded {
				out = StateStarting
			}
		case StateDisabled, StateNone:
			// Contributes nothing: a disabled source is the fold's floor, and no
			// source reports (none).
		case StateHealthy:
			if out == StateDisabled {
				out = StateHealthy
			}
		}
	}
	return out
}

// Source is the two facts the state of a discovery source is derived from
// (the machine file's Derivation, amendment 513): the composite supervisor's
// degraded flag, which E10 sets and E9 clears and no other event touches
// (CP:243-266), and the child resolver's own state (MD, BR, ST). The disabled
// service's fixed source has no composite: Child StateDisabled, flag clear
// (LU:201-208). The cites are the machine file's keys: CP, MD, BR, ST into the
// pinned SDK's pkg/discovery, LU the old server's internal/lumen/service.go.
type Source struct {
	Flagged bool
	Child   State
}

// State is what the composite reports for the source (CP:208-229): degraded
// while the flag is set, else the child's own state.
func (s Source) State() State {
	if s.Flagged {
		return StateDegraded
	}
	return s.Child
}

// ErrTarget is a state derived after an event that the event's cell does not
// name: the facts given are not ones the pinned SDK leaves.
var ErrTarget = errors.New("lumen-discovery-backend: the derived state is not an outcome of the cell")

// DecideCreate is a create, E1 or E11, stepped from (none) (amendment 512):
// made is the source the server's start made. It is the derived state of made
// when the cell names it, the table's refusal when the cell refuses, and
// ErrTarget otherwise.
func DecideCreate(ev Event, made Source) (State, error) {
	return take(StateNone, ev, made.State())
}

// Decide is event ev on an existing source: before are its facts before the
// event, after the facts the event's write leaves. The state is the
// derivation of after when the cell of (before's state, ev) names it; a cell
// with several outcomes is never answered with one chosen here. A refusal is
// the table's *table.Refusal, as Step returned it.
func Decide(before Source, ev Event, after Source) (State, error) {
	return take(before.State(), ev, after.State())
}

// take is one Step towards want. It returns a state only when the cell names
// it, and never swallows the cell's refusal.
func take(from State, ev Event, want State) (State, error) {
	outs, refusal := DiscoveryTable.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return want, nil
		}
	}
	if refusal != nil {
		return "", refusal
	}
	return "", fmt.Errorf("%w: %s x %s derives %s", ErrTarget, from, ev, want)
}

// Outcome of a source's last scan, as the contract's enum names it.
const (
	OutcomeSuccess   = "success"
	OutcomeFailed    = "failed"
	OutcomeTimedOut  = "timed_out"
	OutcomeCancelled = "cancelled"
)

// Backend is the diagnostic status of one discovery source. A zero time is
// "never".
type Backend struct {
	Source              string
	State               State
	LastScanStartedAt   time.Time
	LastScanCompletedAt time.Time
	LastScanSucceededAt time.Time
	NextScanAt          time.Time
	ConsecutiveFailures int
	LastErrorCode       string
	MatchedCount        int
	RejectedCount       int
	LastOutcome         string
}

// Offering is one thing a node offers: a contract served by a model.
type Offering struct {
	Contract   string
	Model      string
	Attributes map[string]string
}

// FoundNode is a Lumi node as mDNS found it, before anything connects to it.
type FoundNode struct {
	// Name is the service instance's name.
	Name string
	// Address is host:port.
	Address string
	// Txt is the service's TXT record.
	Txt map[string]string
}

// Node is one discovered node as the diagnostics see it.
type Node struct {
	ID           string
	Address      string
	Sources      []string
	LastObserved time.Time
	// Described is false until the node describes itself and while the client
	// reconnects to it.
	Described bool
	Version   string
	// Problem explains why a described node is not used (an unsupported
	// protocol version); empty for a usable node.
	Problem string
	// LastError is why the latest attempt to follow the node failed.
	LastError string
	Offerings []Offering
	// RatePerMinute is how many pictures the node finished a minute of late, nil
	// while that is not known (Meter).
	RatePerMinute *float64
}

// Snapshot is the diagnostic view of discovery at one instant.
type Snapshot struct {
	CapturedAt time.Time
	State      State
	Backends   []Backend
	Nodes      []Node
}

// NodeState is how a node is classified: whether it is reachable, whether it
// speaks a supported protocol version, and the contract's error code.
type NodeState struct {
	Transport     string
	Compatibility string
	ErrorCode     string
}

// Transport, compatibility and error code values of the contract.
const (
	TransportConnecting  = "connecting"
	TransportReady       = "ready"
	TransportUnavailable = "unavailable"

	CompatibilityPending      = "pending"
	CompatibilityCompatible   = "compatible"
	CompatibilityIncompatible = "incompatible"

	ErrorTransportUnavailable = "transport_unavailable"
	ErrorProtocolIncompatible = "protocol_incompatible"
)

// Classify reports whether a node is reachable and whether it speaks a
// supported protocol version. A node without a descriptor is still connecting,
// or unavailable once an attempt to reach it has failed (legacy:
// classifyLumenNode).
func Classify(n Node) NodeState {
	switch {
	case !n.Described && n.LastError != "":
		return NodeState{TransportUnavailable, CompatibilityPending, ErrorTransportUnavailable}
	case !n.Described:
		return NodeState{TransportConnecting, CompatibilityPending, ""}
	case n.Problem != "":
		return NodeState{TransportReady, CompatibilityIncompatible, ErrorProtocolIncompatible}
	default:
		return NodeState{TransportReady, CompatibilityCompatible, ""}
	}
}

// NodeTask is a Photos task a node offers and the model behind it.
type NodeTask struct {
	Task  string
	Model string
}

// NodeTasks lists the Photos tasks a node offers and the model behind each,
// distinct, ordered by task and model. A node with a problem offers none.
func NodeTasks(n Node) []NodeTask {
	tasks := []NodeTask{}
	if n.Problem != "" {
		return tasks
	}
	seen := map[NodeTask]struct{}{}
	for _, o := range n.Offerings {
		t := NodeTask{Task: OfferingTask(o.Contract, o.Attributes), Model: o.Model}
		if t.Task == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		tasks = append(tasks, t)
	}
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].Task != tasks[j].Task {
			return tasks[i].Task < tasks[j].Task
		}
		return tasks[i].Model < tasks[j].Model
	})
	return tasks
}

// Counts are the nodes counted by state.
type Counts struct {
	Discovered, Active, Connecting, Unavailable, Pending, Incompatible int
}

// Count counts nodes by state. An active node is compatible and offers at
// least one Photos task (legacy: countLumenNodes).
func Count(nodes []Node) Counts {
	c := Counts{Discovered: len(nodes)}
	for _, n := range nodes {
		s := Classify(n)
		switch s.Transport {
		case TransportConnecting:
			c.Connecting++
		case TransportUnavailable:
			c.Unavailable++
		}
		switch s.Compatibility {
		case CompatibilityPending:
			c.Pending++
		case CompatibilityIncompatible:
			c.Incompatible++
		case CompatibilityCompatible:
			if len(NodeTasks(n)) != 0 {
				c.Active++
			}
		}
	}
	return c
}

// ModelRef names the model that served a request.
type ModelRef struct{ ID, Revision string }

// Embedding is the result of an embedding task.
type Embedding struct {
	Vector []float32
	Space  string
	// Scores holds named scalars computed with an image embedding.
	Scores map[string]float32
	Model  ModelRef
}

// AestheticScore returns the aesthetic score an image embedding carries.
func (e Embedding) AestheticScore() (float32, bool) {
	s, ok := e.Scores[AestheticScoreName]
	return s, ok
}

// Label is one ranked classification label.
type Label struct {
	Label string
	Score float32
}

// Classification is the result of the species task.
type Classification struct {
	Labels   []Label
	LabelSet string
	Model    ModelRef
}

// Box is an axis-aligned rectangle whose origin is its top-left corner.
type Box struct{ X, Y, Width, Height float32 }

// Face is one detected face in pixel coordinates of the decoded image.
type Face struct {
	Box        Box
	Confidence float32
	Landmarks  [][2]float32
	Embedding  []float32
}

// Faces is the result of the face task.
type Faces struct {
	Faces []Face
	Space string
	Model ModelRef
}

// TextRegion is one recognised line or block of text.
type TextRegion struct {
	Text       string
	Confidence float32
	Polygon    [][2]float32
}

// TextRegions is the result of the OCR task.
type TextRegions struct {
	Regions []TextRegion
	Model   ModelRef
}

// Refusals of the client. The old service returned both as plain errors, and
// every caller treated any inference error as "ML unavailable".
var (
	// ErrDisabled is what the Disabled client answers: the integration is off.
	ErrDisabled = errors.New("lumen ML integration is disabled")
	// ErrNoImage is an image the request cannot carry.
	ErrNoImage = errors.New("lumen inference needs an encoded image")
)

// EncodedImage is an encoded image and its media type: the one body an
// inference request carries (INV-76). It is made only here, from bytes the
// caller encoded (the medium derivative or a JPEG frame); the fields are
// unexported so a request cannot carry anything else.
type EncodedImage struct {
	body        []byte
	contentType string
}

// NewEncodedImage is the image of body, or ErrNoImage when body or the media
// type is empty. The bytes are not copied.
func NewEncodedImage(body []byte, contentType string) (EncodedImage, error) {
	if len(body) == 0 || contentType == "" {
		return EncodedImage{}, ErrNoImage
	}
	return EncodedImage{body: body, contentType: contentType}, nil
}

// Bytes is the encoded image.
func (i EncodedImage) Bytes() []byte { return i.body }

// ContentType is the media type of the encoded image.
func (i EncodedImage) ContentType() string { return i.contentType }
