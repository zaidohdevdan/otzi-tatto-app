package ai

// ExtractTask identifies which AI image operation to execute.
type ExtractTask string

const (
	TaskExtractTattoo    ExtractTask = "extract"
	TaskRemoveBackground ExtractTask = "remove_bg"
)

const tattooExtractionPrompt = `Transform ONLY the single primary tattooed design into a clean 2D tattoo thermal transfer stencil (pure #000000 black ink lines on pure solid #FFFFFF white background).
Rules:
1. If the photo shows a full body, distant scenery, or multiple tattoos, extract ONLY the primary / largest focal tattoo and completely remove 100% of skin, warm/orange skin glare, pores, hair, clothing, room objects, wall murals/drawings in the background, secondary distant tattoos, and screenshot UI overlays.
2. Convert ALL shading, color fills, watercolor splashes, and gradients into pure linework: crisp delimited outer contours and clean internal boundaries (e.g., colored shapes become crisp open outlines).
3. Represent realistic depth/shadows ONLY using delicate micro-stippling (fine dotwork) and light guide lines — ZERO solid black/gray blocks, ZERO dark smudges.
4. Unwrap gentle arm/leg/hip curvature so the stencil reads flat front-on with 100% original anatomical and motif proportions.
5. Output ONLY the clean isolated tattoo stencil centered on pure #FFFFFF white, ready for thermal stencil paper.`

const tattooExtractionPromptHD = `PRO STUDIO THERMAL STENCIL MASTER: Redraw ONLY the single primary tattooed design as an ultra-crisp 2D tattoo stencil master in pure #000000 black ink on pure #FFFFFF white background.
Rules:
1. If the photo shows a full body or multiple tattoos, isolate ONLY the primary focal tattoo and erase 100% of human skin, warm/orange lighting shadows, limb contours, hair, clothing, background scenery, wall art/sketches, secondary distant tattoos, and any UI overlays.
2. Output razor-sharp, unbroken outer outlines and fine internal linework — NO gray washes, NO solid color fills, NO watercolor blobs, NO gradient blocks; render colored motifs as clean hollow outlines.
3. Map realistic shadows and volume ONLY with fine hand-drawn micro-stippling (delicate dotwork) and subtle structural contour lines so the tattoo artist has an exact stencil guide.
4. Gently flatten cylindrical limb/body foreshortening into an undistorted 2D layout preserving 100% original pose, facial features, petals, filigree, and fine details.
5. Pure #FFFFFF white paper background only — zero halos, zero gray haze, zero borders.`

const tattooSemanticVisionPrompt = `Detect ONLY the single primary/largest focal tattoo on skin in [ymin,xmin,ymax,xmax] integers in [0,1000]:
- "tattoo_box": tightest box around ALL ink of the single primary tattoo (do NOT include wall paintings, background art, or smaller distant limb tattoos).
- "tattoo_parts": 6-14 tight [ymin,xmin,ymax,xmax] boxes on distinct inked motifs of that primary tattoo.
- "exclude_boxes": [ymin,xmin,ymax,xmax] boxes covering clutter (clothing, hair, room/wall murals, background objects, jewelry, dark limb edges, secondary tattoos).
- "tattoo_polygon": 20-36 clockwise [y,x] vertices hugging ONLY that primary tattoo ink silhouette.
JSON only: {"tattoo_box":[y0,x0,y1,x1],"tattoo_parts":[[y0,x0,y1,x1],...],"exclude_boxes":[[y0,x0,y1,x1],...],"tattoo_polygon":[[y,x],...]}`

const tattooSemanticVisionPromptHD = `HIGH-PRECISION HD VISION: Detect ONLY the single primary/largest focal tattoo on skin in [ymin,xmin,ymax,xmax] integers in [0,1000]:
- "tattoo_box": tightest box enclosing ALL ink of the single primary tattoo (exclude background wall art, clothing, and secondary distant tattoos).
- "tattoo_parts": 8-18 tight [ymin,xmin,ymax,xmax] boxes on distinct inked motifs/linework clusters of that primary tattoo (exclude bare skin gaps).
- "exclude_boxes": [ymin,xmin,ymax,xmax] boxes on non-tattoo clutter (clothes, hair, wall murals, room objects, skin glare/shadows, secondary tattoos).
- "tattoo_polygon": 28-48 clockwise [y,x] vertices hugging ONLY the primary tattooed ink outer edge.
JSON only: {"tattoo_box":[y0,x0,y1,x1],"tattoo_parts":[[y0,x0,y1,x1],...],"exclude_boxes":[[y0,x0,y1,x1],...],"tattoo_polygon":[[y,x],...]}`

const tattooBoxVisionPrompt = `Locate ONLY the tattoo ink in [0,1000]. Exclude clothing, background, jewelry, and bare limb outside ink.
JSON only: {"tattoo_box":{"xmin":0,"ymin":0,"xmax":1000,"ymax":1000}}`

const removeBgSemanticVisionPrompt = `Segment ONLY the background clutter to remove, keeping the ENTIRE main foreground subject (e.g., tattooed limb, body silhouette, or artwork sheet) intact in [ymin,xmin,ymax,xmax] integers in [0,1000]:
- "tattoo_box": tightest box enclosing the foreground subject (including the limb/surface carrying the tattoo or full artwork).
- "tattoo_parts": 4-10 boxes inside the foreground subject to preserve.
- "exclude_boxes": boxes covering ONLY exterior background clutter (walls, furniture, objects, room background, UI frames) outside the foreground subject.
- "tattoo_polygon": 20-36 clockwise [y,x] vertices hugging the outer silhouette of the ENTIRE foreground subject.
JSON only: {"tattoo_box":[y0,x0,y1,x1],"tattoo_parts":[[y0,x0,y1,x1],...],"exclude_boxes":[[y0,x0,y1,x1],...],"tattoo_polygon":[[y,x],...]}`

const removeBgSemanticVisionPromptHD = `HIGH-PRECISION BACKGROUND SEGMENTATION: Preserve the ENTIRE primary foreground subject (e.g., tattooed limb/body area or artwork sheet) and outline only exterior background clutter in [0,1000]:
- "tattoo_box": tightest box enclosing the entire main foreground subject.
- "tattoo_parts": 6-14 tight boxes anchored on the foreground subject.
- "exclude_boxes": boxes covering ONLY background scenery (walls, room objects, sky, furniture, studio floor, screenshot overlays) outside the subject.
- "tattoo_polygon": 28-48 clockwise [y,x] vertices hugging the outer edge of the foreground subject.
JSON only: {"tattoo_box":[y0,x0,y1,x1],"tattoo_parts":[[y0,x0,y1,x1],...],"exclude_boxes":[[y0,x0,y1,x1],...],"tattoo_polygon":[[y,x],...]}`

const removeBgBoxVisionPrompt = `Locate ONLY the main foreground subject (including the tattooed limb or artwork sheet) in [0,1000], excluding room background clutter.
JSON only: {"tattoo_box":{"xmin":0,"ymin":0,"xmax":1000,"ymax":1000}}`

const removeBgPrompt = `Isolate ONLY the main tattoo design or illustration foreground onto a pure solid #FFFFFF white background.
Rules:
1. Remove 100% of the surrounding photographic background (walls, studio table, clothing, hand, arm/leg skin edges, background objects, UI frames, and ambient shadows).
2. PRESERVE the foreground tattoo artwork's original shading, contrast, linework, tonal depth, and colors accurately on pure #FFFFFF white.
3. Do NOT invent or redraw new elements; clean stray smudges and leave crisp edges against #FFFFFF.`

const removeBgPromptHD = `PRO STUDIO BACKGROUND REMOVAL: Precisely separate ONLY the main tattoo artwork / motif from its entire surrounding scene and place it centered on a pure solid #FFFFFF white background.
Rules:
1. Erase 100% of background scenery, clothing, jewelry, skin texture/glare outside the artwork, ambient drop shadows, and screenshot/UI overlays.
2. Preserve micro-details, delicate linework, shading gradients, and true color/gray values of the tattoo design intact against pure #FFFFFF.
3. Crisp, halo-free foreground edges on pure #FFFFFF paper.`

func promptForOptions(opts ExtractOptions) string {
	if opts.Task == TaskRemoveBackground {
		if opts.HD {
			return removeBgPromptHD
		}
		return removeBgPrompt
	}
	if opts.HD {
		return tattooExtractionPromptHD
	}
	return tattooExtractionPrompt
}
