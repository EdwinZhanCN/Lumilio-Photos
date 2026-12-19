package states

// Lane is a class of submission to the writer: the foreground lane serves
// HTTP requests, the background lane loops and workers (DESIGN 6.1).
type Lane uint8

const (
	Foreground Lane = iota
	Background
)

func (l Lane) String() string {
	if l == Background {
		return "background"
	}
	return "foreground"
}

// ForegroundRun is how many foreground submissions are served in a row before
// one background submission is (DESIGN 6.1: after eight, one background).
const ForegroundRun = 8

// NextLane decides which lane the writer serves next. streak is the number of
// foreground submissions served in a row since the last background one;
// foreground and background say whether each lane has a waiting submission.
// ok is false when both are empty. next is the streak after the pick.
//
// Foreground is served first; when the streak has reached ForegroundRun and a
// background submission waits, that one is served and the streak restarts.
// With no background submission waiting the foreground goes on, and the
// streak stays at the run length, so a background submission that arrives is
// served next.
func NextLane(streak int, foreground, background bool) (lane Lane, next int, ok bool) {
	switch {
	case foreground && background:
		if streak >= ForegroundRun {
			return Background, 0, true
		}
		return Foreground, streak + 1, true
	case foreground:
		if streak < ForegroundRun {
			streak++
		}
		return Foreground, streak, true
	case background:
		return Background, 0, true
	}
	return Foreground, streak, false
}
