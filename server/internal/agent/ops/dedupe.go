package ops

import (
	"math/bits"
	"sort"

	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/kernel/id"
)

// phashOf is the old phash.FromVector: the 64-bit hash of a stored 0/1
// vector, or false for a vector of another length.
func phashOf(vec []float32) (uint64, bool) { return duplicate.HashOf(vec) }

// dedupeByPHash keeps the earliest keep members (in ref order) of each
// near-duplicate cluster and every member without a usable hash, in order; it
// answers the kept ids, the clusters of two or more, and how many were removed
// (dedupe.go).
func dedupeByPHash(ids []id.ID, hashOf map[id.ID]uint64, keep int) ([]id.ID, int, int) {
	keep = max(keep, 1)
	hashIDs := make([]id.ID, 0, len(ids))
	hashes := make([]uint64, 0, len(ids))
	for _, a := range ids {
		if h, ok := hashOf[a]; ok {
			hashIDs = append(hashIDs, a)
			hashes = append(hashes, h)
		}
	}
	dropped := map[id.ID]bool{}
	clusters, removed := 0, 0
	for _, group := range clusterHashes(hashes, duplicate.PHashThreshold) {
		if len(group) < 2 {
			continue
		}
		clusters++
		sorted := append([]int(nil), group...)
		sort.Ints(sorted)
		for _, i := range sorted[min(keep, len(sorted)):] {
			dropped[hashIDs[i]] = true
			removed++
		}
	}
	kept := make([]id.ID, 0, len(ids)-removed)
	for _, a := range ids {
		if !dropped[a] {
			kept = append(kept, a)
		}
	}
	return kept, clusters, removed
}

// clusterHashes is the old phash.Cluster: union-find over the pairs that share
// one of the four 16-bit chunks and are within threshold bits; each group is
// indices into hashes, groups in the order of their first member.
func clusterHashes(hashes []uint64, threshold int) [][]int {
	n := len(hashes)
	parent := make([]int, n)
	rank := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	find := func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	type pair struct{ a, b int }
	candidates := map[pair]bool{}
	for chunk := range 4 {
		shift := uint(chunk * 16)
		buckets := map[uint16][]int{}
		for i, h := range hashes {
			buckets[uint16(h>>shift)] = append(buckets[uint16(h>>shift)], i)
		}
		for _, idx := range buckets {
			for i := 0; i < len(idx); i++ {
				for j := i + 1; j < len(idx); j++ {
					candidates[pair{min(idx[i], idx[j]), max(idx[i], idx[j])}] = true
				}
			}
		}
	}
	for p := range candidates {
		if bits.OnesCount64(hashes[p.a]^hashes[p.b]) > threshold {
			continue
		}
		ra, rb := find(p.a), find(p.b)
		if ra == rb {
			continue
		}
		if rank[ra] < rank[rb] {
			ra, rb = rb, ra
		}
		parent[rb] = ra
		if rank[ra] == rank[rb] {
			rank[ra]++
		}
	}
	groups := map[int][]int{}
	var order []int
	for i := range n {
		root := find(i)
		if _, ok := groups[root]; !ok {
			order = append(order, root)
		}
		groups[root] = append(groups[root], i)
	}
	out := make([][]int, 0, len(order))
	for _, root := range order {
		out = append(out, groups[root])
	}
	return out
}
