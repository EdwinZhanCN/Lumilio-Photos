package upload

import (
	"errors"
	"slices"
)

// ErrChunkClaimed is a receive of a chunk index another receive has claimed:
// retryable like busy (amendment 116; its per-part answer is the busy
// Repository's, amendment 143).
var ErrChunkClaimed = errors.New("upload: chunk index claimed by another receive")

// ChunkSizes pairs a received index with the size recorded for it.
type ChunkSizes map[int]int64

// KeptChunks is what a restored manifest keeps: a received chunk is kept only
// when `chunk-<n>` exists with exactly the recorded size; bytes_received is
// recomputed from the kept chunks (contract 5; legacy: session_manager.go:
// 430-451). onDisk reports the size of a chunk file and whether it exists. The
// kept indexes are sorted ascending without repeats.
//
// Each listed index takes upload-chunk crash-restart (ChunkAfterRestart): kept
// is `staged-recorded`, dropped is `absent` (amendment 501). An index the
// manifest does not list (its record had not reached the manifest) is
// `absent` too, and is simply not in received. A step the table does not take
// is the error, and nothing is kept: the caller treats the manifest as
// unreadable.
func KeptChunks(received []int, sizes ChunkSizes, onDisk func(index int) (size int64, ok bool)) (kept []int, bytes int64, err error) {
	for _, index := range received {
		if index < 0 {
			continue
		}
		size, ok := onDisk(index)
		// A listed index was recorded before the restart: staged-recorded,
		// registered-for-merge and merged have the same crash-restart cell,
		// and the manifest does not say which, so the step is taken from
		// staged-recorded.
		to, err := ChunkAfterRestart(ChunkStagedRecorded, ok && size == sizes[index])
		if err != nil {
			return nil, 0, err
		}
		if to == ChunkStagedRecorded {
			kept = append(kept, index)
		}
	}
	slices.Sort(kept)
	kept = slices.Compact(kept)
	for _, index := range kept {
		bytes += sizes[index]
	}
	return kept, bytes, nil
}

// HasAllChunks reports whether registered holds every index of 0..total-1 and
// nothing else (legacy: chunk_merger.go HasAllChunks). A session of no chunks
// never has them all.
func HasAllChunks(registered []int, total int) bool {
	if total <= 0 || len(registered) != total {
		return false
	}
	seen := make([]bool, total)
	for _, i := range registered {
		if i < 0 || i >= total || seen[i] {
			return false
		}
		seen[i] = true
	}
	return true
}

// DecideReceive decides the arrival of a chunk part (upload-chunk receive and
// receive-duplicate). An index already recorded is skipped and stays in its
// state (receive-duplicate); an unrecorded one another receive holds is
// ErrChunkClaimed; otherwise the receive stages it and the next state is
// staged-recorded. A merged or removed index refuses the part (not applicable).
func DecideReceive(s ChunkState, claimed bool) (ChunkState, ChunkEvent, error) {
	if s != ChunkAbsent {
		to, err := decide(ChunkTable, s, ChunkOnReceiveDuplicate, s, nil)
		return to, ChunkOnReceiveDuplicate, err
	}
	if claimed {
		_, err := decide(ChunkTable, s, ChunkOnReceive, s, ErrChunkClaimed)
		return s, ChunkOnReceive, err
	}
	to, err := decide(ChunkTable, s, ChunkOnReceive, ChunkStagedRecorded, nil)
	return to, ChunkOnReceive, err
}

// ChunkAfterRestart is upload-chunk crash-restart for one recorded index
// (amendment 501): `staged-recorded` when its record reached the manifest and
// `chunk-<n>` is on disk at the recorded size (kept), else `absent` (legacy:
// session_manager.go:173-184, 433-450). The state is the cell's.
func ChunkAfterRestart(from ChunkState, kept bool) (ChunkState, error) {
	want := ChunkAbsent
	if kept {
		want = ChunkStagedRecorded
	}
	return decide(ChunkTable, from, ChunkOnCrashRestart, want, nil)
}
