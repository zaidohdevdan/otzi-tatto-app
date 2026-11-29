package stencil

import (
	"image"
	"math"
)

// SourceKind classifies the uploaded artwork so each type gets the right tonal prep.
type SourceKind string

const (
	// SourcePaper is a pencil/ink drawing on paper (low saturation, flat background).
	SourcePaper SourceKind = "paper"
	// SourceFlash is digital or printed colored flash art on a flat background.
	SourceFlash SourceKind = "flash"
	// SourcePhoto is a continuous-tone photo (e.g. a healed tattoo on skin).
	SourcePhoto SourceKind = "photo"
)

const (
	// MaxSourceLongSide caps the decoded source kept in memory for reprocessing.
	MaxSourceLongSide = 2048
	// WorkScale is the oversampling factor used for tonal prep before 203 dpi output.
	WorkScale = 2
)

// DetectContentFrame finds a rectangular photo/content frame surrounded by nearly
// empty, flat margins (e.g. screenshot UI bars with tiny labels/arrows) and returns
// the inner rectangle. It never trims margins that contain meaningful content.
func DetectContentFrame(src image.Image) (image.Rectangle, bool) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 64 || h < 64 {
		return image.Rectangle{}, false
	}
	read := makeRowReader(src)
	row := make([]float32, w*3)
	isContent := func(r, g, bl float32) bool {
		lum := 0.299*r + 0.587*g + 0.114*bl
		mx := max(r, max(g, bl))
		mn := min(r, min(g, bl))
		return lum < 225 || mx-mn > 40
	}

	// Pass 1: column content fraction across all rows.
	colCount := make([]int, w)
	for y := 0; y < h; y++ {
		read(y, row)
		for x := 0; x < w; x++ {
			if isContent(row[3*x], row[3*x+1], row[3*x+2]) {
				colCount[x]++
			}
		}
	}
	colFrac := make([]float64, w)
	for x := range colFrac {
		colFrac[x] = float64(colCount[x]) / float64(h)
	}
	left := findFrameEdge(colFrac, 0.8)
	right := w - findFrameEdge(reversed(colFrac), 0.8)

	// Pass 2: row content fraction restricted to the detected column span.
	span := right - left
	if span < w/2 {
		return image.Rectangle{}, false
	}
	rowFrac := make([]float64, h)
	for y := 0; y < h; y++ {
		read(y, row)
		n := 0
		for x := left; x < right; x++ {
			if isContent(row[3*x], row[3*x+1], row[3*x+2]) {
				n++
			}
		}
		rowFrac[y] = float64(n) / float64(span)
	}
	top := findFrameEdge(rowFrac, 0.9)
	bottom := h - findFrameEdge(reversed(rowFrac), 0.9)

	if left == 0 && top == 0 && right == w && bottom == h {
		return image.Rectangle{}, false
	}

	// Inset slightly so the photo border / drop shadow is not printed.
	inset := max(2, min(w, h)/300)
	if left > 0 {
		left += inset
	}
	if top > 0 {
		top += inset
	}
	if right < w {
		right -= inset
	}
	if bottom < h {
		bottom -= inset
	}
	if right-left < w/2 || bottom-top < h/2 {
		return image.Rectangle{}, false
	}
	return image.Rect(left, top, right, bottom), true
}

func findFrameEdge(frac []float64, innerMin float64) int {
	n := len(frac)
	if n < 16 {
		return 0
	}
	prefix := make([]float64, n+1)
	for i, v := range frac {
		prefix[i+1] = prefix[i] + v
	}
	win := max(4, n/50)
	runMax := 0.0
	for e := 1; e <= n/4; e++ {
		runMax = max(runMax, frac[e-1])
		if runMax > 0.25 {
			return 0 // margin holds real content: never trim it.
		}
		if e < 3 || prefix[e]/float64(e) > 0.06 {
			continue
		}
		end := min(n, e+win)
		inner := (prefix[end] - prefix[e]) / float64(end-e)
		if inner >= innerMin-1e-6 && frac[e] >= 0.5 {
			return e
		}
	}
	return 0
}

func reversed(v []float64) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[len(v)-1-i] = x
	}
	return out
}

// DetectSourceKind classifies the artwork using saturation statistics, neutral
// photo tones, mid-tone ratio, and Shannon entropy of the illumination-normalized
// luminance: drawings/flash have a flat paper background, while photos keep continuous
// mid-tones and higher entropy even after illumination normalization.
func DetectSourceKind(rgb *image.NRGBA, normalized *GrayBuffer) SourceKind {
	n := len(normalized.Data)
	if n == 0 {
		return SourcePaper
	}

	var hist [16]int
	normMid := 0
	for _, v := range normalized.Data {
		if v >= 40 && v <= 215 {
			normMid++
		}
		hist[v>>4]++
	}
	normMidFrac := float64(normMid) / float64(n)

	normEnt := 0.0
	fn := float64(n)
	for _, count := range hist {
		if count == 0 {
			continue
		}
		p := float64(count) / fn
		normEnt -= p * math.Log2(p)
	}

	var rawHist [16]int
	sat, photoTone, rawDarkNeutral, total := 0, 0, 0, 0
	for i := 0; i+3 < len(rgb.Pix); i += 8 {
		r, g, bl := int(rgb.Pix[i]), int(rgb.Pix[i+1]), int(rgb.Pix[i+2])
		lum := 299*r + 587*g + 114*bl
		rawHist[min(15, max(0, (lum/1000)>>4))]++

		chroma := max(r, max(g, bl)) - min(r, min(g, bl))
		if chroma >= 60 {
			sat++
		} else {
			if lum < 210000 {
				photoTone++
			}
			if lum < 80000 {
				rawDarkNeutral++
			}
		}
		total++
	}
	denom := float64(max(1, total))
	satFrac := float64(sat) / denom
	photoToneFrac := float64(photoTone) / denom
	rawDarkFrac := float64(rawDarkNeutral) / denom

	rawEnt := 0.0
	for _, count := range rawHist {
		if count == 0 {
			continue
		}
		p := float64(count) / denom
		rawEnt -= p * math.Log2(p)
	}

	if (normMidFrac >= 0.22 && normEnt >= 2.1) ||
		(normMidFrac >= 0.16 && photoToneFrac >= 0.45) ||
		(rawDarkFrac >= 0.15 && rawEnt >= 3.2 && photoToneFrac >= 0.50) {
		return SourcePhoto
	}
	if satFrac >= 0.06 {
		return SourceFlash
	}
	return SourcePaper
}
