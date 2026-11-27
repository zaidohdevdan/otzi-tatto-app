import { maxStencilWidthCm } from './stencilMetrics';
import { ErasePoint, EraseStroke } from './types';

export const MIN_ERASER_TIP_MM = 1;
export const MAX_ERASER_TIP_MM = 12;
export const DEFAULT_ERASER_TIP_MM = 3;
export const ERASER_TIP_STEP_MM = 0.5;
export const ERASER_TIP_PRESETS_MM = [1.5, 3, 6, 10] as const;
export const MIN_STROKE_POINT_DIST = 0.005;
export const MAX_STROKE_POINTS = 400;

export interface ContainedRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export function computeContainedImageRect(
  boxWidth: number,
  boxHeight: number,
  imgWidth: number,
  imgHeight: number
): ContainedRect {
  if (boxWidth <= 0 || boxHeight <= 0 || imgWidth <= 0 || imgHeight <= 0) {
    return { x: 0, y: 0, width: 0, height: 0 };
  }
  const scale = Math.min(boxWidth / imgWidth, boxHeight / imgHeight);
  const width = imgWidth * scale;
  const height = imgHeight * scale;
  return {
    x: (boxWidth - width) / 2,
    y: (boxHeight - height) / 2,
    width,
    height,
  };
}

export function tipMmToNormalizedRadius(tipMm: number): number {
  const clampedMm = Math.min(
    MAX_ERASER_TIP_MM,
    Math.max(MIN_ERASER_TIP_MM, tipMm)
  );
  const referenceWidthMm = maxStencilWidthCm() * 10;
  return Number((clampedMm / 2 / referenceWidthMm).toFixed(5));
}

export function normalizedRadiusToScreenPx(
  normalizedRadius: number,
  rect: ContainedRect
): number {
  if (rect.width <= 0 || normalizedRadius <= 0) {
    return 2;
  }
  return Math.max(2, normalizedRadius * rect.width);
}

export function pointerToNormalizedPoint(
  localX: number,
  localY: number,
  rect: ContainedRect,
  marginPx = 0
): ErasePoint | null {
  if (rect.width <= 0 || rect.height <= 0) {
    return null;
  }
  if (
    localX < rect.x - marginPx ||
    localX > rect.x + rect.width + marginPx ||
    localY < rect.y - marginPx ||
    localY > rect.y + rect.height + marginPx
  ) {
    return null;
  }
  return {
    x: Number(
      Math.min(1, Math.max(0, (localX - rect.x) / rect.width)).toFixed(4)
    ),
    y: Number(
      Math.min(1, Math.max(0, (localY - rect.y) / rect.height)).toFixed(4)
    ),
  };
}

export function shouldAppendErasePoint(
  prev: ErasePoint | undefined,
  next: ErasePoint,
  minDist = MIN_STROKE_POINT_DIST
): boolean {
  if (!prev) return true;
  const dx = next.x - prev.x;
  const dy = next.y - prev.y;
  return dx * dx + dy * dy >= minDist * minDist;
}

export function strokeToSvgPath(
  stroke: EraseStroke,
  rect: ContainedRect
): string {
  if (stroke.points.length < 2 || rect.width <= 0 || rect.height <= 0) {
    return '';
  }
  return stroke.points
    .map((pt, idx) => {
      const px = rect.x + pt.x * rect.width;
      const py = rect.y + pt.y * rect.height;
      return `${idx === 0 ? 'M' : 'L'} ${px.toFixed(1)} ${py.toFixed(1)}`;
    })
    .join(' ');
}
