package store

import (
	"encoding/json"
	"fmt"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Pin is a row of agent_pins.
type Pin struct {
	ID      id.ID
	User    owner.UserID
	Title   string
	Widget  string
	Mode    agent.PinState
	Plan    json.RawMessage
	Summary string
	// AssetIDs is the stored snapshot, in snapshot order.
	AssetIDs  []id.ID
	Truncated bool
	Layout    agent.Layout
	CreatedAt time.Time
	UpdatedAt time.Time
	// LastRefresh is the last live replay that worked, zero until one did.
	LastRefresh time.Time
}

// Pins is the only Go writer of agent_pins (machine agent-pin-mode).
type Pins struct{}

func pinOf(user owner.UserID, pid, title, widget, mode string, plan db.JSON, summary string, ids db.IDs, truncated int64,
	x, y, w, h int64, created, updated, refresh db.Time) (Pin, error) {
	p := Pin{User: user, Title: title, Widget: widget, Plan: json.RawMessage(plan), Summary: summary,
		AssetIDs: []id.ID(ids), Truncated: truncated != 0,
		Layout:    agent.Layout{X: int(x), Y: int(y), W: int(w), H: int(h)},
		CreatedAt: created.Time, UpdatedAt: updated.Time, LastRefresh: refresh.Time}
	var err error
	if p.ID, err = parseID(pid); err != nil {
		return Pin{}, err
	}
	if p.Mode, err = agent.PinOf(true, mode); err != nil {
		return Pin{}, err
	}
	return p, nil
}

func loadPin(q db.Query, user owner.UserID, pin id.ID) (Pin, error) {
	r, err := getPin(q, getPinParams{PinID: pin.String(), UserID: int64(user)})
	if noRows(err) {
		return Pin{}, agent.ErrNotFound
	}
	if err != nil {
		return Pin{}, err
	}
	return pinOf(user, r.PinID, r.Title, r.Widget, r.Mode, r.Plan, r.Summary, r.AssetIDs, r.Truncated,
		r.LayoutX, r.LayoutY, r.LayoutW, r.LayoutH, r.CreatedAt, r.UpdatedAt, r.LastSuccessfulRefreshAt)
}

// Get is the old GetAgentPin: the pin of the scope's user, agent.ErrNotFound for
// one that is not theirs (agent-pin-mode: an absent pin cannot be hydrated).
func (Pins) Get(sc owner.Scope, pin id.ID) db.Read[Pin] {
	return func(q db.Query) (Pin, error) {
		user, err := userOf(sc)
		if err != nil {
			return Pin{}, err
		}
		return loadPin(q, user, pin)
	}
}

// List is the old ListAgentPins: the user's pins in creation order.
func (Pins) List(sc owner.Scope) db.Read[[]Pin] {
	return func(q db.Query) ([]Pin, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		rows, err := listPins(q, listPinsParams{UserID: int64(user)})
		if err != nil {
			return nil, err
		}
		var out []Pin
		for _, r := range rows {
			p, err := pinOf(user, r.PinID, r.Title, r.Widget, r.Mode, r.Plan, r.Summary, r.AssetIDs, r.Truncated,
				r.LayoutX, r.LayoutY, r.LayoutW, r.LayoutH, r.CreatedAt, r.UpdatedAt, r.LastSuccessfulRefreshAt)
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
		return out, nil
	}
}

// NewPin is a pin request from the board: the ref of a thread to copy, and how
// it is shown.
type NewPin struct {
	Thread string
	Ref    string
	Title  string
	Widget string
	Mode   string
	Layout agent.Layout
	// Now is the instant the ref's visibility is judged at.
	Now time.Time
}

// Create is the old CreateFromRef (events CL, CN, CF): the ref of the scope's
// thread is copied into a durable pin, after the ref is found and its members
// are authorized as a whole; both failures are agent.ErrNotFound. Live mode
// silently becomes frozen when the plan is not replayable; an empty widget is
// the cover card; a non-positive width or height is four.
func (Pins) Create(sc owner.Scope, n NewPin) db.Write[Pin] {
	return func(tx db.Tx) (Pin, error) {
		user, err := userOf(sc)
		if err != nil {
			return Pin{}, err
		}
		ref, err := visibleRef(tx, user, n.Thread, n.Ref, n.Now)
		if err != nil {
			return Pin{}, agent.ErrNotFound
		}
		if _, err := authorized(tx, user, ref.AssetIDs); err != nil {
			return Pin{}, agent.ErrNotFound
		}
		mode, err := agent.PinMode(n.Mode, ref.Plan, int64(user))
		if err != nil {
			return Pin{}, err
		}
		widget := n.Widget
		if widget == "" {
			widget = agent.WidgetCoverCard
		}
		plan, err := json.Marshal(ref.Plan)
		if err != nil {
			return Pin{}, fmt.Errorf("marshal plan: %w", err)
		}
		layout := n.Layout.WithDefaults()
		pid := tx.NewID()
		now := db.TimeOf(tx.Now())
		if err := insertPin(tx, insertPinParams{PinID: pid.String(), UserID: int64(user), Title: n.Title, Widget: widget,
			Mode: mode, Plan: db.JSON(plan), Summary: ref.Summary, AssetIDs: db.IDs(ref.AssetIDs),
			Truncated: boolInt(ref.Truncated), LayoutX: int64(layout.X), LayoutY: int64(layout.Y), LayoutW: int64(layout.W),
			LayoutH: int64(layout.H), CreatedAt: now}); err != nil {
			return Pin{}, fmt.Errorf("create agent pin: %w", err)
		}
		return loadPin(tx, user, pid)
	}
}

// pinWrite is the error of an update of a pin.
func pinWrite(err error) error {
	if err != nil {
		return fmt.Errorf("update agent pin: %w", err)
	}
	return nil
}

// UpdateLayout is the old UpdateAgentPinLayout (event UP): the grid cell is
// written; a pin that is not the user's matches no row and is no error.
func (Pins) UpdateLayout(sc owner.Scope, pin id.ID, l agent.Layout) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(sc)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, pinWrite(updatePinLayout(tx, updatePinLayoutParams{PinID: pin.String(), UserID: int64(user),
			UpdatedAt: db.TimeOf(tx.Now()), LayoutX: int64(l.X), LayoutY: int64(l.Y), LayoutW: int64(l.W), LayoutH: int64(l.H)}))
	}
}

// UpdateTitle is the old UpdateAgentPinTitle (event UP).
func (Pins) UpdateTitle(sc owner.Scope, pin id.ID, title string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(sc)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, pinWrite(updatePinTitle(tx, updatePinTitleParams{PinID: pin.String(), UserID: int64(user),
			UpdatedAt: db.TimeOf(tx.Now()), Title: title}))
	}
}

// UpdateWidget is the old UpdateWidget (event UP): the view is checked against
// the registered ones first (agent.ErrInvalid, the old ErrUnknownWidget), then
// written; no snapshot or plan changes.
func (Pins) UpdateWidget(sc owner.Scope, pin id.ID, widget string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(sc)
		if err != nil {
			return struct{}{}, err
		}
		if !agent.IsKnownWidget(widget) {
			return struct{}{}, fmt.Errorf("%w: unknown widget view", agent.ErrInvalid)
		}
		return struct{}{}, pinWrite(updatePinWidget(tx, updatePinWidgetParams{PinID: pin.String(), UserID: int64(user),
			UpdatedAt: db.TimeOf(tx.Now()), Widget: widget}))
	}
}

// Refreshed is the old TouchAgentPinLiveRefresh (event HO hydrate-ok): the time
// of the last live replay that worked. The mode never changes.
func (Pins) Refreshed(sc owner.Scope, pin id.ID, at time.Time) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(sc)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, pinWrite(touchPinRefresh(tx, touchPinRefreshParams{PinID: pin.String(), UserID: int64(user),
			UpdatedAt: db.TimeOf(tx.Now()), LastSuccessfulRefreshAt: db.TimeOf(at)}))
	}
}

// Delete is the old DeleteAgentPin (event DL): the pin goes; one that is not the
// user's matches no row and is no error (the route still answers "Pin deleted").
func (Pins) Delete(sc owner.Scope, pin id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(sc)
		if err != nil {
			return struct{}{}, err
		}
		if err := deletePin(tx, deletePinParams{PinID: pin.String(), UserID: int64(user)}); err != nil {
			return struct{}{}, fmt.Errorf("delete agent pin: %w", err)
		}
		return struct{}{}, nil
	}
}
