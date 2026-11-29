export type CursorTone = 'dark' | 'light';

export type AdaptiveCursorShape =
  'crosshair' | 'move' | 'nwse' | 'nesw' | 'ns' | 'ew';

export interface ImageLumaGrid {
  width: number;
  height: number;
  data: Uint8ClampedArray;
}

const cursorCache = new Map<string, string>();

const FALLBACK_CURSOR: Record<AdaptiveCursorShape, string> = {
  crosshair: 'crosshair',
  move: 'move',
  nwse: 'nwse-resize',
  nesw: 'nesw-resize',
  ns: 'ns-resize',
  ew: 'ew-resize',
};

/**
 * Resolves whether the cursor should be dark (black) or light (white) from pixel luma [0..255],
 * using hysteresis to prevent rapid flickering along mid-tone edges.
 */
export function resolveCursorToneFromLuma(
  luma: number,
  previousTone?: CursorTone
): CursorTone {
  if (previousTone === 'dark') {
    return luma > 115 ? 'dark' : 'light';
  }
  if (previousTone === 'light') {
    return luma < 145 ? 'light' : 'dark';
  }
  return luma >= 130 ? 'dark' : 'light';
}

/**
 * Downsamples an HTMLImageElement onto an offscreen canvas composited over backdropHex
 * and returns raw RGBA pixels for fast cursor luminance sampling.
 */
export function createImageLumaGrid(
  img: HTMLImageElement,
  backdropHex = '#0b0a0d',
  maxSide = 160
): ImageLumaGrid | null {
  const natW = img.naturalWidth;
  const natH = img.naturalHeight;
  if (!natW || !natH || natW <= 0 || natH <= 0) {
    return null;
  }

  try {
    const scale = Math.min(1, maxSide / Math.max(natW, natH));
    const width = Math.max(1, Math.round(natW * scale));
    const height = Math.max(1, Math.round(natH * scale));
    const canvas = document.createElement('canvas');
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext('2d', { willReadFrequently: true });
    if (!ctx) return null;

    ctx.fillStyle = backdropHex;
    ctx.fillRect(0, 0, width, height);
    ctx.drawImage(img, 0, 0, width, height);
    const imageData = ctx.getImageData(0, 0, width, height);
    return {
      width,
      height,
      data: imageData.data,
    };
  } catch {
    return null;
  }
}

/**
 * Samples average perceived luminance [0..255] around normalized coordinates [0..1]
 * using a 5-point cross kernel. Set invert=true for CSS-inverted stages (e.g. darkroom).
 */
export function sampleLumaAtNormalizedPoint(
  grid: ImageLumaGrid,
  nx: number,
  ny: number,
  invert = false
): number {
  const cx = Math.max(0, Math.min(1, nx));
  const cy = Math.max(0, Math.min(1, ny));
  const px = Math.min(
    grid.width - 1,
    Math.max(0, Math.round(cx * (grid.width - 1)))
  );
  const py = Math.min(
    grid.height - 1,
    Math.max(0, Math.round(cy * (grid.height - 1)))
  );

  const offsets: [number, number][] = [
    [0, 0],
    [-1, 0],
    [1, 0],
    [0, -1],
    [0, 1],
  ];

  let total = 0;
  for (const [ox, oy] of offsets) {
    const sx = Math.min(grid.width - 1, Math.max(0, px + ox));
    const sy = Math.min(grid.height - 1, Math.max(0, py + oy));
    const idx = (sy * grid.width + sx) * 4;
    const r = grid.data[idx] ?? 0;
    const g = grid.data[idx + 1] ?? 0;
    const b = grid.data[idx + 2] ?? 0;
    total += 0.299 * r + 0.587 * g + 0.114 * b;
  }

  const luma = total / offsets.length;
  return invert ? 255 - luma : luma;
}

function buildCursorInnerSvg(
  shape: AdaptiveCursorShape,
  strokeColor: string,
  strokeWidth: number,
  opacity = 1
): string {
  const opAttr = opacity < 1 ? ` stroke-opacity="${opacity}"` : '';
  const common = `stroke="${strokeColor}" stroke-width="${strokeWidth}" stroke-linecap="round" stroke-linejoin="round" fill="none"${opAttr}`;

  switch (shape) {
    case 'crosshair':
      return (
        `<path d="M12 2v6M12 16v6M2 12h6M16 12h6" ${common}/>` +
        `<circle cx="12" cy="12" r="1.2" fill="${strokeColor}"${opacity < 1 ? ` fill-opacity="${opacity}"` : ''}/>`
      );
    case 'move':
      return (
        `<path d="M12 3v18M3 12h18" ${common}/>` +
        `<path d="M9.5 5.5L12 3l2.5 2.5M9.5 18.5L12 21l2.5-2.5M5.5 9.5L3 12l2.5 2.5M18.5 9.5L21 12l-2.5 2.5" ${common}/>`
      );
    case 'nwse':
      return (
        `<path d="M5 5l14 14" ${common}/>` +
        `<path d="M5 10V5h5M19 14v5h-5" ${common}/>`
      );
    case 'nesw':
      return (
        `<path d="M19 5L5 19" ${common}/>` +
        `<path d="M14 5h5v5M10 19H5v-5" ${common}/>`
      );
    case 'ns':
      return (
        `<path d="M12 3v18" ${common}/>` +
        `<path d="M9 6l3-3 3 3M9 18l3 3 3-3" ${common}/>`
      );
    case 'ew':
      return (
        `<path d="M3 12h18" ${common}/>` +
        `<path d="M6 9l-3 3 3 3M18 9l3 3-3 3" ${common}/>`
      );
  }
}

/**
 * Returns a CSS `cursor` property value using a crisp 24x24 SVG cursor
 * with a contrasting outer halo so 'dark' renders unmistakably black on light backgrounds
 * and 'light' renders unmistakably white on dark backgrounds.
 */
export function buildAdaptiveCursorCss(
  shape: AdaptiveCursorShape,
  tone: CursorTone
): string {
  const key = `${shape}:${tone}`;
  const cached = cursorCache.get(key);
  if (cached) return cached;

  const fg = tone === 'dark' ? '#000000' : '#ffffff';
  const halo = tone === 'dark' ? '#ffffff' : '#000000';

  const svg =
    `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">` +
    buildCursorInnerSvg(shape, halo, 3.2, 0.85) +
    buildCursorInnerSvg(shape, fg, 1.6, 1) +
    `</svg>`;

  const value = `url("data:image/svg+xml,${encodeURIComponent(svg)}") 12 12, ${FALLBACK_CURSOR[shape]}`;
  cursorCache.set(key, value);
  return value;
}
