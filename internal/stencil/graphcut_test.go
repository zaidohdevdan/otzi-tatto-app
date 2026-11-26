package stencil

import "testing"

func TestSolveGridMinCutBasicPartition(t *testing.T) {
	const w, h = 24, 24
	n := w * h
	uFg := make([]float64, n)
	uBg := make([]float64, n)
	wH := make([]float64, n)
	wV := make([]float64, n)
	for i := range wH {
		wH[i] = 4.0
		wV[i] = 4.0
	}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if x == 0 || x == w-1 || y == 0 || y == h-1 {
				uBg[idx] = 80.0
			} else if x >= 8 && x <= 15 && y >= 8 && y <= 15 {
				uFg[idx] = 25.0
			} else {
				uBg[idx] = 3.0
			}
		}
	}

	fg := solveGridMinCut(w, h, uFg, uBg, wH, wV)
	for y := 8; y <= 15; y++ {
		for x := 8; x <= 15; x++ {
			if !fg[y*w+x] {
				t.Fatalf("expected core (%d,%d) to stay foreground", x, y)
			}
		}
	}
	if fg[0] || fg[w-1] || fg[(h-1)*w] || fg[n-1] {
		t.Fatal("expected border sink seeds to stay background")
	}
}

func TestSolveGridMinCutBridgesNarrowOpenMouth(t *testing.T) {
	// Ring of strong foreground enclosing neutral cavity with a narrow 4-cell opening
	// on the right wall: a perimeter-regularized min-cut must bridge across the 4-cell
	// mouth rather than paying the long interior cavity perimeter.
	const w, h = 32, 32
	n := w * h
	uFg := make([]float64, n)
	uBg := make([]float64, n)
	wH := make([]float64, n)
	wV := make([]float64, n)
	for i := range wH {
		wH[i] = 6.0
		wV[i] = 6.0
	}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*w + x
			if x == 0 || x == w-1 || y == 0 || y == h-1 {
				uBg[idx] = 90.0
				continue
			}
			inOuter := x >= 6 && x <= 25 && y >= 6 && y <= 25
			inInner := x >= 9 && x <= 22 && y >= 9 && y <= 22
			inMouth := x >= 22 && x <= 26 && y >= 14 && y <= 17
			if inOuter && !inInner && !inMouth {
				uFg[idx] = 30.0
			} else if !inOuter {
				uBg[idx] = 4.0
			} else if inInner {
				// Mild negative bias inside cavity (insufficient to overcome perimeter cost through narrow mouth)
				uBg[idx] = 0.25
			}
		}
	}

	fg := solveGridMinCut(w, h, uFg, uBg, wH, wV)
	keptInner, totalInner := 0, 0
	for y := 10; y <= 21; y++ {
		for x := 10; x <= 21; x++ {
			totalInner++
			if fg[y*w+x] {
				keptInner++
			}
		}
	}
	if keptInner != totalInner {
		t.Fatalf("expected min-cut to bridge 4-cell mouth and keep all %d interior cells, kept %d", totalInner, keptInner)
	}
	if fg[2*w+2] || fg[29*w+29] {
		t.Fatal("expected exterior background outside ring to remain background")
	}
}
