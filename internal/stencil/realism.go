package stencil

import (
	"math"
	"sync"
)

var (
	blueNoiseOnce sync.Once
	blueNoiseTbl  [1024]float32
)

// BlueNoise32 returns a deterministic 32x32 toroidal Void-and-Cluster (Ulichney 1993)
// threshold matrix with values uniformly distributed in (0, 1).
func BlueNoise32() *[1024]float32 {
	blueNoiseOnce.Do(func() {
		const size = 32
		const n = size * size
		const kInit = 102 // ~10% initial sparse binary pattern
		const sigma = 1.5

		var gauss [size][size]float64
		twoSigmaSq := 2.0 * sigma * sigma
		for dy := 0; dy < size; dy++ {
			my := min(dy, size-dy)
			for dx := 0; dx < size; dx++ {
				mx := min(dx, size-dx)
				gauss[dy][dx] = math.Exp(-float64(mx*mx+my*my) / twoSigmaSq)
			}
		}

		addEnergy := func(energy *[n]float64, idx int, sign float64) {
			px := idx % size
			py := idx / size
			for y := 0; y < size; y++ {
				dy := y - py
				if dy < 0 {
					dy = -dy
				}
				row := y * size
				for x := 0; x < size; x++ {
					dx := x - px
					if dx < 0 {
						dx = -dx
					}
					energy[row+x] += sign * gauss[dy][dx]
				}
			}
		}

		var pat [n]uint8
		var energy [n]float64

		// Deterministic xorshift64 PRNG to seed kInit unique pixels.
		rng := uint64(0x9E3779B97F4A7C15)
		nextRand := func() uint64 {
			rng ^= rng << 13
			rng ^= rng >> 7
			rng ^= rng << 17
			return rng
		}

		placed := 0
		for placed < kInit {
			idx := int(nextRand() % uint64(n))
			if pat[idx] == 0 {
				pat[idx] = 1
				addEnergy(&energy, idx, 1.0)
				placed++
			}
		}

		// Initial relaxation: swap tightest cluster with largest void until settled.
		for swap := 0; swap < 200; swap++ {
			clusterIdx := -1
			maxE := -math.MaxFloat64
			for i := 0; i < n; i++ {
				if pat[i] == 1 && energy[i] > maxE {
					maxE = energy[i]
					clusterIdx = i
				}
			}
			if clusterIdx < 0 {
				break
			}

			pat[clusterIdx] = 0
			addEnergy(&energy, clusterIdx, -1.0)

			voidIdx := -1
			minE := math.MaxFloat64
			for i := 0; i < n; i++ {
				if pat[i] == 0 && energy[i] < minE {
					minE = energy[i]
					voidIdx = i
				}
			}

			if voidIdx < 0 || voidIdx == clusterIdx {
				pat[clusterIdx] = 1
				addEnergy(&energy, clusterIdx, 1.0)
				break
			}

			pat[voidIdx] = 1
			addEnergy(&energy, voidIdx, 1.0)
		}

		var rank [n]int

		// Phase 1: remove tightest clusters down to rank 0.
		p1 := pat
		e1 := energy
		for r := kInit - 1; r >= 0; r-- {
			bestIdx := -1
			maxE := -math.MaxFloat64
			for i := 0; i < n; i++ {
				if p1[i] == 1 && e1[i] > maxE {
					maxE = e1[i]
					bestIdx = i
				}
			}
			rank[bestIdx] = r
			p1[bestIdx] = 0
			addEnergy(&e1, bestIdx, -1.0)
		}

		// Phases 2 & 3 unified: fill largest voids from rank kInit up to n-1.
		for r := kInit; r < n; r++ {
			bestIdx := -1
			minE := math.MaxFloat64
			for i := 0; i < n; i++ {
				if pat[i] == 0 && energy[i] < minE {
					minE = energy[i]
					bestIdx = i
				}
			}
			rank[bestIdx] = r
			pat[bestIdx] = 1
			addEnergy(&energy, bestIdx, 1.0)
		}

		for i, r := range rank {
			blueNoiseTbl[i] = float32((float64(r) + 0.5) / float64(n))
		}
	})
	return &blueNoiseTbl
}

// MeasureInkCoveragePct returns the percentage [0..100] of black pixels in the final 1-bit output.
func MeasureInkCoveragePct(bin []uint8, invert bool) float64 {
	if len(bin) == 0 {
		return 0
	}
	black := 0
	for _, v := range bin {
		if (!invert && v != 0) || (invert && v == 0) {
			black++
		}
	}
	return 100.0 * float64(black) / float64(len(bin))
}
