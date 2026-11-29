import { describe, expect, it } from 'vitest';
import {
  buildAdaptiveCursorCss,
  ImageLumaGrid,
  resolveCursorToneFromLuma,
  sampleLumaAtNormalizedPoint,
} from '@/lib/adaptiveCursor';

function makeSolidGrid(
  width: number,
  height: number,
  r: number,
  g: number,
  b: number
): ImageLumaGrid {
  const data = new Uint8ClampedArray(width * height * 4);
  for (let i = 0; i < width * height; i++) {
    const idx = i * 4;
    data[idx] = r;
    data[idx + 1] = g;
    data[idx + 2] = b;
    data[idx + 3] = 255;
  }
  return { width, height, data };
}

describe('adaptiveCursor', () => {
  it('resolves dark cursor on white backgrounds and light cursor on dark backgrounds with hysteresis', () => {
    expect(resolveCursorToneFromLuma(255)).toBe('dark');
    expect(resolveCursorToneFromLuma(0)).toBe('light');

    // Hysteresis keeps dark above 115
    expect(resolveCursorToneFromLuma(125, 'dark')).toBe('dark');
    expect(resolveCursorToneFromLuma(110, 'dark')).toBe('light');

    // Hysteresis keeps light below 145
    expect(resolveCursorToneFromLuma(135, 'light')).toBe('light');
    expect(resolveCursorToneFromLuma(150, 'light')).toBe('dark');
  });

  it('samples pixel luminance cleanly and supports inverted darkroom surface', () => {
    const whiteGrid = makeSolidGrid(8, 8, 255, 255, 255);
    const blackGrid = makeSolidGrid(8, 8, 0, 0, 0);

    expect(sampleLumaAtNormalizedPoint(whiteGrid, 0.5, 0.5)).toBeCloseTo(
      255,
      1
    );
    expect(sampleLumaAtNormalizedPoint(whiteGrid, 0.5, 0.5, true)).toBeCloseTo(
      0,
      1
    );

    expect(sampleLumaAtNormalizedPoint(blackGrid, -0.5, 2.5)).toBeCloseTo(0, 1);
    expect(
      sampleLumaAtNormalizedPoint(blackGrid, 0.25, 0.75, true)
    ).toBeCloseTo(255, 1);
  });

  it('builds SVG data URL cursors with matching foreground color and fallback', () => {
    const darkCrosshair = buildAdaptiveCursorCss('crosshair', 'dark');
    expect(darkCrosshair).toContain('data:image/svg+xml,');
    expect(darkCrosshair).toContain('%23000000');
    expect(darkCrosshair).toMatch(/,\s*crosshair$/);

    const lightMove = buildAdaptiveCursorCss('move', 'light');
    expect(lightMove).toContain('data:image/svg+xml,');
    expect(lightMove).toContain('%23ffffff');
    expect(lightMove).toMatch(/,\s*move$/);

    expect(buildAdaptiveCursorCss('nwse', 'dark')).toMatch(/,\s*nwse-resize$/);
    expect(buildAdaptiveCursorCss('nesw', 'light')).toMatch(/,\s*nesw-resize$/);
    expect(buildAdaptiveCursorCss('ns', 'dark')).toMatch(/,\s*ns-resize$/);
    expect(buildAdaptiveCursorCss('ew', 'light')).toMatch(/,\s*ew-resize$/);
  });
});
