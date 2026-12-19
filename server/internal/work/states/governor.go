package states

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"time"
)

// ExecClass is the governor's scheduling class: a higher value is more urgent
// (legacy: server/internal/work/execution/governor.go; the opposite order of
// Class, as in the old code).
type ExecClass int

const (
	ClassMaintenance ExecClass = 1
	ClassBackground  ExecClass = 2
	ClassInteractive ExecClass = 3
)

// Valid says whether c is one of the three classes.
func (c ExecClass) Valid() bool { return c >= ClassMaintenance && c <= ClassInteractive }

func (c ExecClass) String() string {
	switch c {
	case ClassInteractive:
		return "interactive"
	case ClassBackground:
		return "background"
	case ClassMaintenance:
		return "maintenance"
	default:
		return "background"
	}
}

// ClassFromQoS maps a delivery's service class onto the governor's.
func ClassFromQoS(c Class) (ExecClass, error) {
	switch c {
	case Interactive:
		return ClassInteractive, nil
	case Background:
		return ClassBackground, nil
	case Maintenance:
		return ClassMaintenance, nil
	default:
		return 0, fmt.Errorf("invalid execution QoS class %d", c)
	}
}

// Resources is a vector over the six resources of `[execution]`.
type Resources struct {
	CPU         int64
	DiskIO      int64
	ImageCodec  int64
	VideoCodec  int64
	Inference   int64
	MemoryBytes int64
}

// Valid says whether no component is negative.
func (r Resources) Valid() bool {
	return r.CPU >= 0 && r.DiskIO >= 0 && r.ImageCodec >= 0 && r.VideoCodec >= 0 && r.Inference >= 0 && r.MemoryBytes >= 0
}

// Fits says whether r is within capacity on every component.
func (r Resources) Fits(capacity Resources) bool {
	return r.CPU <= capacity.CPU && r.DiskIO <= capacity.DiskIO && r.ImageCodec <= capacity.ImageCodec &&
		r.VideoCodec <= capacity.VideoCodec && r.Inference <= capacity.Inference && r.MemoryBytes <= capacity.MemoryBytes
}

// Add is the component-wise sum.
func (r Resources) Add(o Resources) Resources {
	return Resources{r.CPU + o.CPU, r.DiskIO + o.DiskIO, r.ImageCodec + o.ImageCodec, r.VideoCodec + o.VideoCodec,
		r.Inference + o.Inference, r.MemoryBytes + o.MemoryBytes}
}

// Sub is the component-wise difference.
func (r Resources) Sub(o Resources) Resources {
	return Resources{r.CPU - o.CPU, r.DiskIO - o.DiskIO, r.ImageCodec - o.ImageCodec, r.VideoCodec - o.VideoCodec,
		r.Inference - o.Inference, r.MemoryBytes - o.MemoryBytes}
}

// Waiter is one queued request as the admission scan reads it.
type Waiter struct {
	Class     ExecClass
	Resources Resources
}

// blocked marks the resources on which inUse + requested exceeds capacity.
func blocked(inUse, requested, capacity Resources) Resources {
	var b Resources
	if inUse.CPU+requested.CPU > capacity.CPU {
		b.CPU = 1
	}
	if inUse.DiskIO+requested.DiskIO > capacity.DiskIO {
		b.DiskIO = 1
	}
	if inUse.ImageCodec+requested.ImageCodec > capacity.ImageCodec {
		b.ImageCodec = 1
	}
	if inUse.VideoCodec+requested.VideoCodec > capacity.VideoCodec {
		b.VideoCodec = 1
	}
	if inUse.Inference+requested.Inference > capacity.Inference {
		b.Inference = 1
	}
	if inUse.MemoryBytes+requested.MemoryBytes > capacity.MemoryBytes {
		b.MemoryBytes = 1
	}
	return b
}

func overlaps(requested, b Resources) bool {
	return requested.CPU > 0 && b.CPU > 0 ||
		requested.DiskIO > 0 && b.DiskIO > 0 ||
		requested.ImageCodec > 0 && b.ImageCodec > 0 ||
		requested.VideoCodec > 0 && b.VideoCodec > 0 ||
		requested.Inference > 0 && b.Inference > 0 ||
		requested.MemoryBytes > 0 && b.MemoryBytes > 0
}

// NextAdmissible is the admission scan of execution-claim E6: the index of
// the first admissible waiter, or -1. A waiter is admissible when it fits in
// the free capacity and no waiter before it of the same or a higher class is
// blocked on a resource it needs (FIFO per blocked resource, backfill for
// independent resources); a higher class bypasses a blocked lower-class head;
// among admissible waiters the highest class wins, ties go to the earliest.
func NextAdmissible(inUse, capacity Resources, waiters []Waiter) int {
	best := -1
	var bestClass ExecClass
	for i, cand := range waiters {
		if !inUse.Add(cand.Resources).Fits(capacity) {
			continue
		}
		ok := true
		for j := 0; j < i; j++ {
			prev := waiters[j]
			if cand.Class > prev.Class {
				continue
			}
			if overlaps(cand.Resources, blocked(inUse, prev.Resources, capacity)) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if best == -1 || cand.Class > bestClass {
			best, bestClass = i, cand.Class
		}
	}
	return best
}

// ErrWaitQueueFull is the answer of execution-claim E3.
var ErrWaitQueueFull = errors.New("execution admission queue is full")

// ErrInvalidRequest is the answer of execution-claim E4 (oversize or
// negative request).
var ErrInvalidRequest = errors.New("resource request exceeds capacity or is invalid")

// ToolSession is the process execution parameters of external media tools.
type ToolSession struct {
	Threads        int
	SoftwarePreset string
	HardwareAccel  string
}

// Budget is the host capacity granted to execution (`[execution]`).
type Budget struct {
	Capacity     Resources
	MacroWorkers int
	MaxWaiting   int
	Tools        ToolSession
}

// Validate checks that the capacities and the tool settings are consistent
// (legacy: execution/budget.go Validate).
func (b Budget) Validate() error {
	c := b.Capacity
	if !c.Valid() || c.MemoryBytes < 0 {
		return errors.New("execution budget resource capacities must be non-negative")
	}
	if c.CPU == 0 && c.ImageCodec == 0 && c.VideoCodec == 0 && c.Inference == 0 {
		return errors.New("execution budget requires at least one compute slot (cpu, image_codec, video_codec, inference)")
	}
	if c.MemoryBytes < 64<<20 {
		return fmt.Errorf("execution budget memory_bytes %d must be at least 64 MiB", c.MemoryBytes)
	}
	if c.CPU >= 1 && int64(b.Tools.Threads) > c.CPU {
		return fmt.Errorf("ffmpeg_threads (%d) cannot exceed execution cpu budget (%d)", b.Tools.Threads, c.CPU)
	}
	return nil
}

// DeriveMacroWorkers is min(32, 2*(cpu+image+video+inference)) bounded to [2, 32].
func DeriveMacroWorkers(capacity Resources) int {
	w := int(2 * (capacity.CPU + capacity.ImageCodec + capacity.VideoCodec + capacity.Inference))
	if w > 32 {
		w = 32
	}
	if w < 2 {
		w = 2
	}
	return w
}

// Workers is MacroWorkers when set (>= 2), else the derived width.
func (b Budget) Workers() int {
	if b.MacroWorkers >= 2 {
		return b.MacroWorkers
	}
	return DeriveMacroWorkers(b.Capacity)
}

// WaitBound is the bound of the waiting queue: MaxWaiting, or eight per
// worker and at least 256.
func (b Budget) WaitBound() int {
	if b.MaxWaiting > 0 {
		return b.MaxWaiting
	}
	return max(b.Workers()*8, 256)
}

// FFmpegThreadsArg is the argv pair for the transcoding thread count.
func (s ToolSession) FFmpegThreadsArg() []string {
	t := s.Threads
	if t <= 0 {
		t = 1
	}
	return []string{"-threads", strconv.Itoa(t)}
}

// FFmpegPresetArg is the argv pair for the software transcode preset.
func (s ToolSession) FFmpegPresetArg() []string {
	p := s.SoftwarePreset
	if p == "" {
		p = "veryfast"
	}
	return []string{"-preset", p}
}

// Distribution is a bounded view of recorded waits.
type Distribution struct {
	Count    int64
	Total    time.Duration
	P50      time.Duration
	P95      time.Duration
	P99      time.Duration
	Max      time.Duration
	Overflow uint64
}

const (
	histSubBits  = 3
	histSubCount = 1 << histSubBits
	histHighest  = int64(2 * time.Hour / time.Microsecond)
)

// Histogram keeps recorded waits in fixed log-linear buckets (microseconds,
// eight per power of two), so it is bounded whatever is recorded.
// TODO(port): the old governor used an HDR histogram with three significant
// figures; quantiles here are the upper bound of a bucket, at most 12.5%
// above the sample. The numbers are runtime diagnostics no recording reads.
type Histogram struct {
	buckets  [64 * histSubCount]int64
	count    int64
	total    time.Duration
	max      time.Duration
	overflow uint64
}

func bucketOf(v int64) int {
	if v < histSubCount {
		return int(v)
	}
	n := bits.Len64(uint64(v)) // v in [2^(n-1), 2^n)
	sub := int((v >> (n - 1 - histSubBits)) & (histSubCount - 1))
	return (n-histSubBits)*histSubCount + sub
}

func bucketUpper(i int) int64 {
	if i < histSubCount {
		return int64(i)
	}
	n := i/histSubCount + histSubBits
	sub := int64(i % histSubCount)
	low := (int64(histSubCount) + sub) << (n - 1 - histSubBits)
	return low + (int64(1) << (n - 1 - histSubBits)) - 1
}

// Record adds one wait.
func (h *Histogram) Record(d time.Duration) {
	h.total += d
	us := d.Microseconds()
	if d > 0 && us == 0 {
		us = 1
	}
	if us < 0 {
		us = 0
	}
	if us > histHighest {
		us = histHighest
		h.overflow++
	}
	h.buckets[bucketOf(us)]++
	h.count++
	if d > h.max {
		h.max = d
	}
}

func (h *Histogram) quantile(q float64) time.Duration {
	target := int64(float64(h.count)*q/100 + 0.5)
	if target < 1 {
		target = 1
	}
	var seen int64
	for i, n := range h.buckets {
		seen += n
		if seen >= target {
			return min(time.Duration(bucketUpper(i))*time.Microsecond, h.max)
		}
	}
	return h.max
}

// Snapshot is the distribution so far.
func (h *Histogram) Snapshot() Distribution {
	if h.count == 0 {
		return Distribution{}
	}
	return Distribution{Count: h.count, Total: h.total, P50: h.quantile(50), P95: h.quantile(95),
		P99: h.quantile(99), Max: h.max, Overflow: h.overflow}
}

// ClaimStep checks one move of a claim against the table of
// execution-claim, as JobStep does for a delivery.
func ClaimStep(from ClaimState, ev ClaimEvent, to ClaimState) error {
	outcomes, refusal := ClaimTable.Step(from, ev)
	if len(outcomes) == 0 && refusal != nil {
		return refusal
	}
	for _, o := range outcomes {
		if o.State == to {
			return nil
		}
	}
	return fmt.Errorf("execution-claim: event %q in state %q does not lead to %q", ev, from, to)
}
