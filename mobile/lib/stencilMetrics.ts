import { PrinterWidthMm } from './types';

// Thermal ESC/POS printers run at 203 dpi (~8 dots/mm = 80 dots/cm).
export const DOTS_PER_CM = 80;

export function maxPrintableWidthCm(printerWidthMm: PrinterWidthMm): number {
  return printerWidthMm === 80 ? 7.2 : 4.8;
}

export function computePhysicalSizeCm(
  widthPx: number,
  heightPx: number,
  scalePct = 100
): { widthCm: number; heightCm: number } {
  const pct = Math.min(100, Math.max(25, scalePct));
  const widthCm = (widthPx * (pct / 100)) / DOTS_PER_CM;
  const heightCm = heightPx / DOTS_PER_CM;
  return { widthCm, heightCm };
}

export function formatCm(value: number): string {
  return value.toFixed(1).replace('.', ',');
}

export function formatSizeCm(widthCm: number, heightCm: number): string {
  return `${formatCm(widthCm)} × ${formatCm(heightCm)} cm`;
}

export function getPhysicalWidthPresetsCm(
  printerWidthMm: PrinterWidthMm
): { widthCm: number; label: string; scalePct: number }[] {
  const maxCm = maxPrintableWidthCm(printerWidthMm);
  return ([100, 85, 70, 50] as const).map((scalePct) => {
    const widthCm = Number(((maxCm * scalePct) / 100).toFixed(1));
    return {
      scalePct,
      widthCm,
      label: `${formatCm(widthCm)} cm`,
    };
  });
}

export function widthCmToScalePct(
  targetCm: number,
  printerWidthMm: PrinterWidthMm
): number {
  const maxCm = maxPrintableWidthCm(printerWidthMm);
  return Math.min(100, Math.max(25, Math.round((targetCm / maxCm) * 100)));
}

export interface InkCoverageStatus {
  level: 'ideal' | 'moderate' | 'heavy';
  label: string;
  variant: 'success' | 'warning' | 'error';
  warningMessage?: string;
}

export function classifyInkCoverage(pct: number): InkCoverageStatus {
  if (pct <= 25) {
    return {
      level: 'ideal',
      label: 'Ótimo',
      variant: 'success',
    };
  }
  if (pct <= 38) {
    return {
      level: 'moderate',
      label: 'Médio',
      variant: 'warning',
    };
  }
  return {
    level: 'heavy',
    label: 'Pesado',
    variant: 'error',
    warningMessage:
      'Cobertura de tinta alta (> 38%): risco de borrar na pele. Experimente Lineart/Dotwork ou reduza o detalhe.',
  };
}
