package world

import (
	"math"
	"testing"
)

func TestLinearInterpolate(t *testing.T) {
	a := float64(2)
	b := float64(8)
	tt := float64(0.25)
	result := linearInterpolate(a, b, tt)

	if result != 3.5 {
		t.Errorf("Incorrect value, expected 3.5, got %f", result)
	}

	a = float64(2)
	b = float64(8)
	tt = float64(0)
	result = linearInterpolate(a, b, tt)

	if result != 2 {
		t.Errorf("Incorrect value, expected 2, got %f", result)
	}

	a = float64(2)
	b = float64(8)
	tt = float64(0.5)
	result = linearInterpolate(a, b, tt)

	if result != 5 {
		t.Errorf("Incorrect value, expected 5, got %f", result)
	}

	a = float64(2)
	b = float64(8)
	tt = float64(1)
	result = linearInterpolate(a, b, tt)

	if result != 8 {
		t.Errorf("Incorrect value, expected 8, got %f", result)
	}
}

func TestGridValue(t *testing.T) {
	seed := int64(42)
	ix := int64(10)
	iz := int64(20)
	firstGV := gridValue(seed, ix, iz)
	seed = int64(42)
	ix = int64(10)
	iz = int64(20)
	secondGV := gridValue(seed, ix, iz)

	if firstGV != secondGV {
		t.Errorf("Expected gridValue to be deterministic, but got different values: %f and %f", firstGV, secondGV)
	}

	seed = int64(43)
	ix = int64(10)
	iz = int64(20)
	thirdGV := gridValue(seed, ix, iz)

	if firstGV == thirdGV {
		t.Errorf("Expected gridValue to change with different seed, but got the same value: %f", firstGV)
	}
}

func TestEqualSumCollision(t *testing.T) {
	seed := int64(42)
	ix := int64(10)
	iz := int64(20)
	firstMix := deterministicMix(seed, ix, iz)
	ix = int64(11)
	iz = int64(19)
	secondMix := deterministicMix(seed, ix, iz)

	if firstMix == secondMix {
		t.Errorf("Equal-sum coordinates produced the same mix: %d and %d", firstMix, secondMix)
	}
}

func TestHeight(t *testing.T) {
	seed := int64(25)
	ix := float64(14)
	iz := float64(19)
	resultH := height(seed, ix, iz)
	resultGV := gridValue(seed, int64(ix), int64(iz))

	if resultH != resultGV {
		t.Errorf("height(%d, %g, %g) = %f, want gridValue(%d, %d, %d) = %f", seed, ix, iz, resultH, seed, int64(ix), int64(iz), resultGV)
	}
}

func TestHeightInterpolatesAcrossX(t *testing.T) {
	var seed int64
	left := gridValue(seed, 14, 19)
	right := gridValue(seed, 15, 19)
	want := linearInterpolate(left, right, 0.25)
	got := height(seed, 14.25, 19)
	if got != want {
		t.Errorf("got %f, want %f", got, want)
	}
}

func TestHeightInterpolatesAcrossZ(t *testing.T) {
	seed := int64(42)
	near := gridValue(seed, 14, 19)
	far := gridValue(seed, 14, 20)
	want := linearInterpolate(near, far, 0.25)
	got := height(seed, 14, 19.25)
	if got != want {
		t.Errorf("height(%d, 14, 19.25) = %f, want %f", seed, got, want)
	}
}

func TestChunks(t *testing.T) {
	for _, tc := range []struct{ seed, x, z int64 }{{42, 0, 0}, {7, -1, 2}, {-4, 3, -2}} {
		chunk := GenChunk(tc.seed, tc.x, tc.z)
		if chunk != GenChunk(tc.seed, tc.x, tc.z) {
			t.Errorf("chunk %v is not repeatable", tc)
		}
		for z := range chunk {
			for x, h := range chunk[z] {
				if h < 0 || h > 1 {
					t.Errorf("height outside range: %v", h)
				}
				if x == 0 || z == 0 || x == ChunkSize-1 || z == ChunkSize-1 {
					want := Height(tc.seed, float64(tc.x*ChunkSize+int64(x)), float64(tc.z*ChunkSize+int64(z)))
					if h != want {
						t.Errorf("incorrect edge sample at %d,%d", x, z)
					}
				}
			}
		}
	}
}

func BenchmarkGenChunk(b *testing.B) {
	for i := 0; i < b.N; i++ {
		GenChunk(42, 0, 0)
	}
}

func TestNeighboringChunkBoundaries(t *testing.T) {
	for _, tc := range []struct{ x, z int64 }{{0, 0}, {-1, -1}} {
		chunk := GenChunk(42, tc.x, tc.z)
		east := GenChunk(42, tc.x+1, tc.z)
		south := GenChunk(42, tc.x, tc.z+1)
		for i := 0; i < ChunkSize; i++ {
			// Adjacent samples are one unit apart; the noise grid is 16 units wide.
			if math.Abs(chunk[i][ChunkSize-1]-east[i][0]) > 1.0/16 || math.Abs(chunk[ChunkSize-1][i]-south[0][i]) > 1.0/16 {
				t.Errorf("discontinuity at chunk %v boundary, offset %d", tc, i)
			}
		}
	}
}
