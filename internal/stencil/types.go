package stencil

import "image"

// Algorithm identifies which binarization algorithm produced the stencil.
type Algorithm string

const (
	AlgorithmOriginal     Algorithm = "original"
	AlgorithmBWRealism    Algorithm = "bw_realism"
	AlgorithmColorRealism Algorithm = "color_realism"
	AlgorithmStipple      Algorithm = "stipple"
	AlgorithmStudioLine   Algorithm = "studio_line"
	AlgorithmShadingMap   Algorithm = "shading_map"
	AlgorithmBlackwork    Algorithm = "blackwork"
	AlgorithmDotwork      Algorithm = "dotwork"
)

// Mode selects the deterministic stencil rendering style.
type Mode string

const (
	ModeOriginal     Mode = "original"
	ModeBWRealism    Mode = "bw_realism"
	ModeColorRealism Mode = "color_realism"
	ModeStipple      Mode = "stipple"
	ModeStudioLine   Mode = "studio_line"
	ModeShadingMap   Mode = "shading_map"
	ModeBlackwork    Mode = "blackwork"
	ModeDotwork      Mode = "dotwork"
)

const (
	// Width58mmPx is the printable pixel width for 58 mm thermal printers (203 dpi).
	Width58mmPx = 384
	// Width80mmPx is the printable pixel width for 80 mm thermal printers (203 dpi).
	Width80mmPx = 576
)

// CropRect defines a normalized [0..1] crop region applied after orientation.
type CropRect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ErasePoint is a normalized image coordinate where (0,0) is top-left and (1,1) is bottom-right.
type ErasePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// EraseStroke defines a circular brush stroke (radius normalized relative to image width)
// painted onto the final stencil to erase unwanted ink pixels.
type EraseStroke struct {
	Radius float64      `json:"radius"`
	Points []ErasePoint `json:"points"`
}

// Params controls stencil generation, editing, and reprocessing.
type Params struct {
	// Threshold adjusts the binarization/dither threshold (-50 to +50).
	Threshold int
	// Invert flips black and white pixels in the final 1-bit PNG.
	Invert bool
	// PrinterWidthMM selects target thermal paper width (58 or 80).
	PrinterWidthMM int
	// Mode selects the studio refinement rendering style.
	Mode Mode
	// RotateDeg rotates the image clockwise (0, 90, 180, 270).
	RotateDeg int
	// Crop optionally crops the oriented image using normalized [0..1] coordinates.
	Crop *CropRect
	// RemoveBg removes border-connected background pixels before binarization.
	RemoveBg bool
	// ScalePct scales artwork within the paper width (50..100, default 100).
	ScalePct int
	// StrokeWidth dilates ink pixels (0, 1, 2) to thicken faint lines.
	StrokeWidth int
	// Paper selects the transfer medium (thermal = default, stencil = hectographic).
	Paper Paper
	// Mirror flips the final stencil horizontally.
	Mirror bool
	// HDMode enables 3x supersampling and fine micro-line enhancement (Pro tier).
	HDMode bool
	// EraseStrokes applies deterministic freehand eraser strokes after mirroring.
	EraseStrokes []EraseStroke
}

// Paper identifies the target transfer medium.
type Paper string

const (
	// PaperThermal is common direct thermal paper (default).
	PaperThermal Paper = "thermal"
	// PaperStencil is thermal/hectographic tattoo stencil paper (needs >= 2 px lines).
	PaperStencil Paper = "stencil"
)

// WidthForPaperMM maps printer paper width in millimeters to thermal dot width.
func WidthForPaperMM(mm int) int {
	if mm == 80 {
		return Width80mmPx
	}
	return Width58mmPx
}

// GrayBuffer stores an 8-bit grayscale image in row-major order.
type GrayBuffer struct {
	Width  int
	Height int
	Data   []uint8
}

// PreparedImage holds both the decoded/oriented source image and the prepared
// grayscale buffers (BT.601 luminance for shaded/outline and HSV Value for lineart)
// so editing & filter parameters can be re-run without re-upload.
type PreparedImage struct {
	Source    image.Image
	ColorImg  *image.NRGBA
	Gray      *GrayBuffer
	LineGray  *GrayBuffer
	BaseGray  *GrayBuffer
	ToneGray  *GrayBuffer
	Gray2x    *GrayBuffer
	BgMask    []bool
	Kind      SourceKind
	Width     int
	Height    int
	WidthPx   int
	RotateDeg int
	RemoveBg  bool
	ScalePct  int
	HDMode    bool
	Crop      *CropRect
}

// ApproxBytes estimates the memory retained by a cached PreparedImage.
func (p *PreparedImage) ApproxBytes() int {
	if p == nil {
		return 0
	}
	total := len(p.BgMask)
	if p.ColorImg != nil {
		total += len(p.ColorImg.Pix)
	}
	switch s := p.Source.(type) {
	case *image.NRGBA:
		total += len(s.Pix)
	case nil:
	default:
		b := s.Bounds()
		total += b.Dx() * b.Dy() * 4
	}
	for _, g := range []*GrayBuffer{p.Gray, p.LineGray, p.BaseGray, p.ToneGray, p.Gray2x} {
		if g != nil {
			total += len(g.Data)
		}
	}
	return total
}

// Result contains the 1-bit PNG bytes and metadata returned by the Stencil Engine.
type Result struct {
	PNGBytes       []byte
	WidthPx        int
	HeightPx       int
	Algorithm      Algorithm
	SourceKind     SourceKind
	InkCoveragePct float64
	ProcessingMs   int64
}
