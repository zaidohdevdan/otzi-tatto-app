package httpapi

import (
	"encoding/json"
	"strconv"
	"strings"

	"otzi-tattoo-api/internal/ai"
	"otzi-tattoo-api/internal/stencil"
)

type reprocessRequest struct {
	Threshold    int                   `json:"threshold"`
	Invert       bool                  `json:"invert"`
	WidthMM      int                   `json:"width_mm"`
	Mode         string                `json:"mode"`
	RotateDeg    int                   `json:"rotate_deg"`
	RemoveBg     bool                  `json:"remove_bg"`
	ScalePct     int                   `json:"scale_pct"`
	StrokeWidth  int                   `json:"stroke_width"`
	Crop         *stencil.CropRect     `json:"crop"`
	Paper        string                `json:"paper"`
	Mirror       bool                  `json:"mirror"`
	HD           *bool                 `json:"hd,omitempty"`
	Task         string                `json:"task,omitempty"`
	EraseStrokes []stencil.EraseStroke `json:"erase_strokes"`
}

func (req reprocessRequest) toStencilParams() stencil.Params {
	return stencil.Params{
		Threshold:      clampThreshold(req.Threshold),
		Invert:         req.Invert,
		PrinterWidthMM: parseWidthMMInt(req.WidthMM),
		Mode:           parseMode(req.Mode),
		RotateDeg:      parseRotateDeg(req.RotateDeg),
		RemoveBg:       false,
		ScalePct:       parseScalePct(req.ScalePct),
		StrokeWidth:    parseStrokeWidth(req.StrokeWidth),
		Crop:           req.Crop,
		Paper:          parsePaper(req.Paper),
		Mirror:         req.Mirror,
		EraseStrokes:   req.EraseStrokes,
	}
}

func parseAITask(raw string, fallback ai.ExtractTask) ai.ExtractTask {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(ai.TaskRemoveBackground), "remove-bg", "bg":
		return ai.TaskRemoveBackground
	case string(ai.TaskExtractTattoo), "extract-ai", "":
		if fallback != "" {
			return fallback
		}
		return ai.TaskExtractTattoo
	default:
		if fallback != "" {
			return fallback
		}
		return ai.TaskExtractTattoo
	}
}

func isValidJobID(id string) bool {
	if len(id) < 4 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func parsePaper(raw string) stencil.Paper {
	if strings.EqualFold(strings.TrimSpace(raw), string(stencil.PaperStencil)) {
		return stencil.PaperStencil
	}
	return stencil.PaperThermal
}

func parseIntDefault(raw string, def int) int {
	return clampThreshold(parseIntRaw(raw, def))
}

func clampThreshold(v int) int {
	if v < -50 {
		return -50
	}
	if v > 50 {
		return 50
	}
	return v
}

func parseIntRaw(raw string, def int) int {
	if strings.TrimSpace(raw) == "" {
		return def
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return v
}

func parseMode(raw string) stencil.Mode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(stencil.ModeOriginal):
		return stencil.ModeOriginal
	case string(stencil.ModeBWRealism):
		return stencil.ModeBWRealism
	case string(stencil.ModeColorRealism):
		return stencil.ModeColorRealism
	case string(stencil.ModeStipple):
		return stencil.ModeStipple
	case string(stencil.ModeStudioLine):
		return stencil.ModeStudioLine
	case string(stencil.ModeShadingMap):
		return stencil.ModeShadingMap
	case string(stencil.ModeBlackwork):
		return stencil.ModeBlackwork
	case string(stencil.ModeDotwork):
		return stencil.ModeDotwork
	default:
		return stencil.ModeStudioLine
	}
}

func parseRotateDeg(deg int) int {
	norm := ((deg % 360) + 360) % 360
	switch norm {
	case 90, 180, 270:
		return norm
	default:
		return 0
	}
}

func parseScalePct(pct int) int {
	if pct <= 0 {
		return 100
	}
	if pct < 25 {
		return 25
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func parseStrokeWidth(sw int) int {
	if sw <= 0 {
		return 0
	}
	if sw >= 2 {
		return 2
	}
	return 1
}

func parseCropJSON(raw string) *stencil.CropRect {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var crop stencil.CropRect
	if err := json.Unmarshal([]byte(trimmed), &crop); err != nil {
		return nil
	}
	return &crop
}

func parseEraseStrokesJSON(raw string) []stencil.EraseStroke {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var strokes []stencil.EraseStroke
	if err := json.Unmarshal([]byte(trimmed), &strokes); err != nil {
		return nil
	}
	return strokes
}

func parseBoolDefault(raw string, def bool) bool {
	if strings.TrimSpace(raw) == "" {
		return def
	}
	v, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return v
}

func parseWidthMM(raw string) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 80
	}
	return parseWidthMMInt(v)
}

func parseWidthMMInt(mm int) int {
	if mm == 58 {
		return 58
	}
	return 80
}
