package states

import (
	"errors"
	"sort"
)

// ErrOwnershipActive is the refusal of acquire-all while ownership is on.
var ErrOwnershipActive = errors.New("runtime storage ownership is already active")

// ClaimKind is what a claim decides (runtime-storage-ownership).
type ClaimKind uint8

const (
	// ClaimNoop: ownership is off, or the key is already held.
	ClaimNoop ClaimKind = iota + 1
	// ClaimTake: the key is unclaimed; try the OS lock once.
	ClaimTake
	// ClaimFollow: the lock file at the new key is the one already held under
	// another key; re-key it (event follow-moved-tree).
	ClaimFollow
)

// Claim is a decision.
type Claim struct {
	Kind ClaimKind
	From string // the old key, for ClaimFollow
}

// Ownership is the pure map of held claims: key to the identity of the lock
// file (os.SameFile) held under it.
type Ownership struct {
	on   bool
	held map[string]string
}

// NewOwnership returns ownership in the state ownership-off.
func NewOwnership() *Ownership { return &Ownership{} }

// On reports ownership enforced.
func (o *Ownership) On() bool { return o.on }

// Keys is the number of keys held.
func (o *Ownership) Keys() int { return len(o.held) }

// State of a key.
func (o *Ownership) State(key string) OwnState {
	switch {
	case !o.on:
		return OwnOwnershipOff
	default:
		if _, ok := o.held[key]; ok {
			return OwnHeld
		}
		return OwnUnclaimed
	}
}

// AcquireAll turns ownership on. It is refused when it is on already.
func (o *Ownership) AcquireAll() error {
	if o.on {
		return ErrOwnershipActive
	}
	o.on, o.held = true, map[string]string{}
	return nil
}

// DecideClaim says what a claim of key does, given the identity of the lock
// file at key (empty when the file has none yet). A held key is a no-op; an
// identity already held under another key is a re-key, never a second lock.
func (o *Ownership) DecideClaim(key, identity string) Claim {
	if !o.on {
		return Claim{Kind: ClaimNoop}
	}
	if _, ok := o.held[key]; ok {
		return Claim{Kind: ClaimNoop}
	}
	if identity != "" {
		for k, id := range o.held {
			if id == identity {
				return Claim{Kind: ClaimFollow, From: k}
			}
		}
	}
	return Claim{Kind: ClaimTake}
}

// Hold records the lock taken under key (event claim, unclaimed to held).
func (o *Ownership) Hold(key, identity string) {
	if o.on {
		o.held[key] = identity
	}
}

// Follow re-keys a held claim (event follow-moved-tree).
func (o *Ownership) Follow(from, to string) {
	if id, ok := o.held[from]; ok && o.on {
		delete(o.held, from)
		o.held[to] = id
	}
}

// Release drops the claim of key (events detach and undo-release); it reports
// whether one was held. Releasing an unclaimed key is a no-op.
func (o *Ownership) Release(key string) bool {
	if _, ok := o.held[key]; !ok {
		return false
	}
	delete(o.held, key)
	return true
}

// ReleaseAll turns ownership off and returns the keys that were held (event
// release-all; never refused, amendment 158), in reverse key order.
func (o *Ownership) ReleaseAll() []string {
	keys := make([]string, 0, len(o.held))
	for k := range o.held {
		keys = append(keys, k)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(keys)))
	o.on, o.held = false, nil
	return keys
}
