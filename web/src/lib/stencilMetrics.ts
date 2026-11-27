export const DOTS_PER_CM = 80;
export const STANDARD_STENCIL_WIDTH_CM = 7.2;
export const DEFAULT_STENCIL_WIDTH_PX = 576;

export function maxStencilWidthCm(): number {
  return STANDARD_STENCIL_WIDTH_CM;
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

export function getPhysicalWidthPresetsCm(): {
  widthCm: number;
  label: string;
  scalePct: number;
}[] {
  return ([100, 85, 70, 50] as const).map((scalePct) => {
    const widthCm = Number(
      ((STANDARD_STENCIL_WIDTH_CM * scalePct) / 100).toFixed(1)
    );
    return {
      scalePct,
      widthCm,
      label: `${formatCm(widthCm)} cm`,
    };
  });
}

export function widthCmToScalePct(targetCm: number): number {
  return Math.min(
    100,
    Math.max(25, Math.round((targetCm / STANDARD_STENCIL_WIDTH_CM) * 100))
  );
}

export interface InkCoverageStatus {
  level: 'ideal' | 'moderate' | 'heavy';
  label: string;
  tone: 'emerald' | 'amber' | 'red';
  warningMessage?: string;
}

export function classifyInkCoverage(pct: number): InkCoverageStatus {
  if (pct <= 25) {
    return { level: 'ideal', label: 'Ótimo', tone: 'emerald' };
  }
  if (pct <= 38) {
    return { level: 'moderate', label: 'Médio', tone: 'amber' };
  }
  return {
    level: 'heavy',
    label: 'Pesado',
    tone: 'red',
    warningMessage:
      'Cobertura alta (> 38%): risco de borrar na pele. Experimente Lineart/Dotwork ou ajuste o limiar.',
  };
}

/**
 * Masks email PII for subtle header/account badges per frontend data-handling policy.
 */
export function maskEmail(email: string): string {
  const trimmed = email.trim();
  const at = trimmed.indexOf('@');
  if (at <= 1) return trimmed;
  return `${trimmed[0]}***${trimmed.slice(at)}`;
}
