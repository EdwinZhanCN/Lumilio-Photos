package meaning

import (
	"math"
	"runtime"
	"sort"
	"sync"
)

// chunks is into how many parts a loop over the pictures is cut. It is fixed,
// and each part's result is added in order, so a sum does not depend on the
// number of cores.
const chunks = 32

// inChunks runs f over [0, n) cut into chunks, in parallel.
func inChunks(n int, f func(chunk, from, to int)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(runtime.GOMAXPROCS(0), 1))
	for c := range chunks {
		from, to := c*n/chunks, (c+1)*n/chunks
		if from == to {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			f(c, from, to)
		}()
	}
	wg.Wait()
}

func dot(a, b []float32) float32 {
	var s0, s1, s2, s3 float32
	b = b[:len(a)]
	i := 0
	for ; i+4 <= len(a); i += 4 {
		s0 += a[i] * b[i]
		s1 += a[i+1] * b[i+1]
		s2 += a[i+2] * b[i+2]
		s3 += a[i+3] * b[i+3]
	}
	for ; i < len(a); i++ {
		s0 += a[i] * b[i]
	}
	return s0 + s1 + s2 + s3
}

func distance2(a, b []float32) float32 {
	var s0, s1, s2, s3 float32
	b = b[:len(a)]
	i := 0
	for ; i+4 <= len(a); i += 4 {
		d0, d1, d2, d3 := a[i]-b[i], a[i+1]-b[i+1], a[i+2]-b[i+2], a[i+3]-b[i+3]
		s0 += d0 * d0
		s1 += d1 * d1
		s2 += d2 * d2
		s3 += d3 * d3
	}
	for ; i < len(a); i++ {
		d := a[i] - b[i]
		s0 += d * d
	}
	return s0 + s1 + s2 + s3
}

// Usable reports a vector with a direction: of a finite length above zero.
func Usable(v []float32) bool {
	length := float64(dot(v, v))
	return length > 0 && !math.IsInf(length, 0) && !math.IsNaN(length)
}

// Basis is the reduction of the vectors: their mean and the directions in which
// they differ the most (the principal components), largest first.
type Basis struct {
	Mean []float32
	Axes [][]float32
}

// FitBasis finds the basis of a sample of equally long vectors, by subspace
// iteration: no covariance matrix is built, so its cost is a few passes over the
// sample.
func FitBasis(sample [][]float32) Basis {
	if len(sample) == 0 {
		return Basis{}
	}
	dims := len(sample[0])
	sum := make([]float64, dims)
	for _, v := range sample {
		for i, x := range v {
			sum[i] += float64(x)
		}
	}
	mean := make([]float32, dims)
	for i := range mean {
		mean[i] = float32(sum[i] / float64(len(sample)))
	}
	k := min(Dims, dims, len(sample)-1)
	if k <= 0 {
		return Basis{Mean: mean}
	}
	rng := splitmix(1)
	axes := make([][]float32, k)
	for i := range axes {
		axes[i] = make([]float32, dims)
		for j := range axes[i] {
			axes[i][j] = float32(rng.normal())
		}
	}
	axes = orthonormal(axes, nil)
	var spread []float64
	for range 8 {
		axes, spread = basisPass(sample, mean, axes)
		axes = orthonormal(axes, spread)
	}
	return Basis{Mean: mean, Axes: axes}
}

// basisPass multiplies the axes by the sample's covariance: each centred vector
// weighted by its projections. spread is the squared length of each projection.
func basisPass(sample [][]float32, mean []float32, axes [][]float32) ([][]float32, []float64) {
	k, dims := len(axes), len(mean)
	type part struct {
		axes   [][]float32
		spread []float64
	}
	parts := make([]part, chunks)
	inChunks(len(sample), func(c, from, to int) {
		p := part{axes: make([][]float32, k), spread: make([]float64, k)}
		for i := range p.axes {
			p.axes[i] = make([]float32, dims)
		}
		centred := make([]float32, dims)
		for _, v := range sample[from:to] {
			for i := range centred {
				centred[i] = v[i] - mean[i]
			}
			for i, axis := range axes {
				y := dot(centred, axis)
				p.spread[i] += float64(y) * float64(y)
				out := p.axes[i]
				for j, x := range centred {
					out[j] += y * x
				}
			}
		}
		parts[c] = p
	})
	out := make([][]float32, k)
	spread := make([]float64, k)
	for i := range out {
		out[i] = make([]float32, dims)
		for _, p := range parts {
			if p.axes == nil {
				continue
			}
			spread[i] += p.spread[i]
			for j, x := range p.axes[i] {
				out[i][j] += x
			}
		}
	}
	return out, spread
}

// orthonormal makes the axes unit length and orthogonal (Gram-Schmidt, twice
// for stability), in the order of spread when it is given, so the directions of
// the largest spread settle first. An axis that vanishes, as in a sample with
// fewer directions than axes, is dropped.
func orthonormal(axes [][]float32, spread []float64) [][]float32 {
	order := make([]int, len(axes))
	for i := range order {
		order[i] = i
	}
	if spread != nil {
		sort.SliceStable(order, func(a, b int) bool { return spread[order[a]] > spread[order[b]] })
	}
	out := make([][]float32, 0, len(axes))
	for _, i := range order {
		axis := axes[i]
		before := math.Sqrt(float64(dot(axis, axis)))
		for range 2 {
			for _, done := range out {
				p := dot(axis, done)
				for j := range axis {
					axis[j] -= p * done[j]
				}
			}
		}
		length := math.Sqrt(float64(dot(axis, axis)))
		if length <= before*1e-5 || length == 0 {
			continue
		}
		for j := range axis {
			axis[j] = float32(float64(axis[j]) / length)
		}
		out = append(out, axis)
	}
	return out
}

// Reduce is a vector in the basis.
func (b Basis) Reduce(v []float32) []float32 {
	out := make([]float32, len(b.Axes))
	for i, axis := range b.Axes {
		out[i] = dot(v, axis) - dot(b.Mean, axis)
	}
	return out
}
