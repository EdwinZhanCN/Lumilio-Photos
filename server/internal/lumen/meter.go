package lumen

import (
	"math"
	"time"
)

// RateWindow is how far back a node's rate looks.
const RateWindow = 5 * time.Minute

// Meter counts the work the nodes finish, for their rate. The SDK does not say
// which node served a request, so a request counts for the one node that could
// have served it; when several could, none of their rates is known.
type Meter struct {
	started time.Time
	nodes   map[string]*counts
}

// counts is one node's work: how much of each task was finished in each minute,
// and the last request that may have been its or another's.
type counts struct {
	finished map[string]map[int64]int
	shared   time.Time
}

// NewMeter starts counting at now.
func NewMeter(now time.Time) *Meter { return &Meter{started: now, nodes: map[string]*counts{}} }

// Servers names the nodes that could have served a task with a model.
func Servers(nodes []Node, task string, model ModelRef) []string {
	var out []string
	for _, n := range nodes {
		if Classify(n).Compatibility != CompatibilityCompatible {
			continue
		}
		for _, t := range NodeTasks(n) {
			if t.Task == task && (model.ID == "" || t.Model == model.ID) {
				out = append(out, n.ID)
				break
			}
		}
	}
	return out
}

// Finished counts one finished request of a task that servers could have
// served.
func (m *Meter) Finished(servers []string, task string, now time.Time) {
	for _, node := range servers {
		c := m.nodes[node]
		if c == nil {
			c = &counts{finished: map[string]map[int64]int{}}
			m.nodes[node] = c
		}
		if len(servers) > 1 {
			c.shared = now
			continue
		}
		minutes := c.finished[task]
		if minutes == nil {
			minutes = map[int64]int{}
			c.finished[task] = minutes
		}
		minutes[now.Unix()/60]++
		for minute := range minutes {
			if minute < oldest(now) {
				delete(minutes, minute)
			}
		}
	}
}

// oldest is the first minute a rate counts: the window's whole minutes before
// the one that runs.
func oldest(now time.Time) int64 { return now.Unix()/60 - int64(RateWindow/time.Minute) }

// Rate is how many pictures a node finished a minute of late, by its busiest
// task: each task reads a picture once, so their sum would count it several
// times. A video counts for each frame that is read of it. It is rounded to a tenth, and nil while the node's share of the work is not known.
func (m *Meter) Rate(node string, now time.Time) *float64 {
	var rate float64
	c := m.nodes[node]
	if c != nil {
		if !c.shared.IsZero() && now.Sub(c.shared) < RateWindow {
			return nil
		}
		for _, minutes := range c.finished {
			total := 0
			for minute, n := range minutes {
				if minute >= oldest(now) {
					total += n
				}
			}
			rate = max(rate, float64(total))
		}
	}
	since := time.Unix(oldest(now)*60, 0)
	if m.started.After(since) {
		since = m.started
	}
	rate /= max(now.Sub(since), time.Minute).Minutes()
	rate = math.Round(rate*10) / 10
	return &rate
}
