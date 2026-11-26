import {
  computeContainedImageRect,
  MAX_ERASER_TIP_MM,
  MIN_ERASER_TIP_MM,
  normalizedRadiusToScreenPx,
  shouldAppendErasePoint,
  strokeToSvgPath,
  tipMmToNormalizedRadius,
  touchToNormalizedPoint,
} from '@/lib/eraserGeometry';

describe('eraserGeometry', () => {
  it('computes centered contain rect for portrait image inside wider container', () => {
    const rect = computeContainedImageRect(400, 400, 384, 768);
    expect(rect).toEqual({ x: 100, y: 0, width: 200, height: 400 });
  });

  it('computes centered contain rect for landscape image inside taller container', () => {
    const rect = computeContainedImageRect(300, 500, 600, 300);
    expect(rect).toEqual({ x: 0, y: 175, width: 300, height: 150 });
  });

  it('returns zero rect for non-positive dimensions', () => {
    expect(computeContainedImageRect(0, 400, 384, 512)).toEqual({
      x: 0,
      y: 0,
      width: 0,
      height: 0,
    });
  });

  it('converts tip diameter in mm to clamped normalized radius for 58mm and 80mm paper', () => {
    // 4.8 mm diameter on 48 mm printable width -> 2.4 / 48 = 0.05
    expect(tipMmToNormalizedRadius(4.8, 58)).toBeCloseTo(0.05, 5);
    // Same physical tip size is a smaller fraction of 72 mm printable width (80mm paper)
    expect(tipMmToNormalizedRadius(4.8, 80)).toBeCloseTo(2.4 / 72, 5);
    // Clamps to min/max mm bounds
    expect(tipMmToNormalizedRadius(0.1, 58)).toBe(
      tipMmToNormalizedRadius(MIN_ERASER_TIP_MM, 58)
    );
    expect(tipMmToNormalizedRadius(50, 58)).toBe(
      tipMmToNormalizedRadius(MAX_ERASER_TIP_MM, 58)
    );
  });

  it('scales normalized radius to screen pixels with a 2px minimum floor', () => {
    const rect = { x: 0, y: 0, width: 300, height: 400 };
    expect(normalizedRadiusToScreenPx(0.05, rect)).toBe(15);
    expect(normalizedRadiusToScreenPx(0.001, rect)).toBe(2);
  });

  it('maps container touches to normalized coordinates and respects margins', () => {
    const rect = { x: 50, y: 20, width: 200, height: 100 };
    expect(touchToNormalizedPoint(150, 70, rect)).toEqual({ x: 0.5, y: 0.5 });
    expect(touchToNormalizedPoint(45, 70, rect, 0)).toBeNull();
    expect(touchToNormalizedPoint(45, 70, rect, 10)).toEqual({
      x: -0.025,
      y: 0.5,
    });
  });

  it('decimates redundant move points and formats SVG paths', () => {
    const p0 = { x: 0.1, y: 0.2 };
    expect(shouldAppendErasePoint(undefined, p0)).toBe(true);
    expect(shouldAppendErasePoint(p0, { x: 0.101, y: 0.201 })).toBe(false);
    expect(shouldAppendErasePoint(p0, { x: 0.12, y: 0.2 })).toBe(true);

    const rect = { x: 10, y: 20, width: 200, height: 100 };
    expect(
      strokeToSvgPath(
        {
          radius: 0.05,
          points: [
            { x: 0.1, y: 0.2 },
            { x: 0.6, y: 0.7 },
          ],
        },
        rect
      )
    ).toBe('M 30.0 40.0 L 130.0 90.0');
    expect(strokeToSvgPath({ radius: 0.05, points: [p0] }, rect)).toBe('');
  });
});
