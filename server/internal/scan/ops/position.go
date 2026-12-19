package ops

import (
	"sort"
	"strings"

	"lumilio.dev/server/internal/scan"
)

// frame is one directory whose subdirectories are still to be walked.
type frame struct {
	directory string
	children  []string
	index     int
}

// Position is where a depth-first pre-order walk stands: the directory it
// starts at, and the directories whose subdirectories are still to come. A
// directory's diff commits before any of its subdirectories (legacy: walk.go
// walkTurn).
type Position struct {
	rootPending bool
	scope       string
	stack       []frame
}

// StartAt is a walk that has not begun: the scope is the first directory.
func StartAt(scope string) *Position { return &Position{rootPending: true, scope: scope} }

// Resume rebuilds the position after a committed cursor from the disk: each
// ancestor's remaining subdirectories, outermost first, then the cursor's own
// children. subdirectories returns the sorted names of the directories a walk
// descends into below a directory (nil when it cannot be listed).
// Directories that changed behind the cursor are left to the next scan. A
// cursor that is not within the scope, or none, starts the walk over (legacy:
// walk.go rebuild).
func Resume(scope string, cursor *string, subdirectories func(directory string) []string) *Position {
	if cursor == nil || !scan.Within(scope, *cursor) {
		return StartAt(scope)
	}
	chain := []string{*cursor}
	for current := *cursor; current != scope; {
		current = scan.ParentOf(current)
		chain = append(chain, current)
	}
	p := &Position{scope: scope}
	for i := len(chain) - 1; i >= 0; i-- {
		directory := chain[i]
		children := subdirectories(directory)
		position := 0
		if i > 0 {
			next := chain[i-1]
			name := next[strings.LastIndexByte(next, '/')+1:]
			position = sort.SearchStrings(children, name)
			if position < len(children) && children[position] == name {
				position++
			}
		}
		p.stack = append(p.stack, frame{directory: directory, children: children, index: position})
	}
	return p
}

// Next is the next directory to walk, false when the walk is done.
func (p *Position) Next() (string, bool) {
	if p.rootPending {
		p.rootPending = false
		return p.scope, true
	}
	for len(p.stack) > 0 {
		top := &p.stack[len(p.stack)-1]
		if top.index < len(top.children) {
			child := scan.Join(top.directory, top.children[top.index])
			top.index++
			return child, true
		}
		p.stack = p.stack[:len(p.stack)-1]
	}
	return "", false
}

// Descend adds the subdirectories of a directory whose diff has committed.
func (p *Position) Descend(directory string, children []string) {
	p.stack = append(p.stack, frame{directory: directory, children: children})
}
