import { maxPrintableWidthCm } from './stencilMetrics';
import { ErasePoint, EraseStroke, PrinterWidthMm } from './types';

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

/**
 * Computes the rendered rectangle for an Image with resizeMode="contain"
 * inside a container box of size (boxWidth, boxHeight).
 */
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

/**
 * Converts physical tip diameter in mm to a radius normalized against the stencil width,
 * accounting for 203 dpi thermal printable width (48 mm on 58mm roll, 72 mm on 80mm roll).
 */
export function tipMmToNormalizedRadius(
  tipMm: number,
  printerWidthMm: PrinterWidthMm
): number {
  const clampedMm = Math.min(
    MAX_ERASER_TIP_MM,
    Math.max(MIN_ERASER_TIP_MM, tipMm)
  );
  const printableWidthMm = maxPrintableWidthCm(printerWidthMm) * 10;
  return Number((clampedMm / 2 / printableWidthMm).toFixed(5));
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

/**
 * Maps local container touch coordinates into normalized [0..1] image coordinates,
 * allowing an optional touch margin (e.g., tip radius) around the image edge.
 */
export function touchToNormalizedPoint(
  touchX: number,
  touchY: number,
  rect: ContainedRect,
  marginPx = 0
): ErasePoint | null {
  if (rect.width <= 0 || rect.height <= 0) {
    return null;
  }
  if (
    touchX < rect.x - marginPx ||
    touchX > rect.x + rect.width + marginPx ||
    touchY < rect.y - marginPx ||
    touchY > rect.y + rect.height + marginPx
  ) {
    return null;
  }
  return {
    x: Number(((touchX - rect.x) / rect.width).toFixed(4)),
    y: Number(((touchY - rect.y) / rect.height).toFixed(4)),
  };
}

export function shouldAppendErasePoint(
  prev: ErasePoint | undefined,
  next: ErasePoint,
  minDist = MIN_STROKE_POINT_DIST
): boolean {
  if (!prev) {
    return true;
  }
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
    .map((p, idx) => {
      const px = (rect.x + p.x * rect.width).toFixed(1);
      const py = (rect.y + p.y * rect.height).toFixed(1);
      return `${idx === 0 ? 'M' : 'L'} ${px} ${py}`;
    })
    .join(' ');
}
