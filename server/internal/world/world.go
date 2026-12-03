package world

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
)

func linearInterpolate(a, b, t float64) float64 {
	return a + (b-a)*t
}

func gridValue(seed, ix, iz int64) float64 {
	r := rand.New(rand.NewSource(deterministicMix(seed, ix, iz)))
	return r.Float64()
}

func deterministicMix(seed, ix, iz int64) int64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%d,%d,%d", seed, ix, iz)
	return int64(h.Sum64())
}

func normalize(bits int64) float64 {
	return float64(bits%1000) / 1000.0
}

func height(seed int64, x, z float64) float64 {
	x0 := int64(math.Floor(x))
	z0 := int64(math.Floor(z))
	leftX := gridValue(seed, x0, z0)
	rightX := gridValue(seed, x0+1, z0)
	leftZ := gridValue(seed, x0, z0+1)
	rightZ := gridValue(seed, x0+1, z0+1)
	lowerRow := linearInterpolate(leftX, rightX, x-float64(x0))
	upperRow := linearInterpolate(leftZ, rightZ, x-float64(x0))
	return linearInterpolate(lowerRow, upperRow, z-float64(z0))
}

// ChunkSize is the number of terrain samples along each side of a chunk.
const ChunkSize = 32

// Chunk stores heights in row-major order: h[z][x].
type Chunk [ChunkSize][ChunkSize]float64

// Height returns a repeatable terrain height in the range [0, 1].
func Height(seed int64, x, z float64) float64 {
	return height(seed, x/16, z/16)
}

// GenChunk samples a chunk in world coordinates, including negative chunks.
func GenChunk(seed, cx, cz int64) Chunk {
	var chunk Chunk
	for z := range chunk {
		for x := range chunk[z] {
			chunk[z][x] = Height(seed, float64(cx*ChunkSize+int64(x)), float64(cz*ChunkSize+int64(z)))
		}
	}
	return chunk
}
