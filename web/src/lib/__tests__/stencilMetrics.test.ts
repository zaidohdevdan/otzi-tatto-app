import { describe, expect, it } from 'vitest';
import {
  classifyInkCoverage,
  computePhysicalSizeCm,
  DOTS_PER_CM,
  formatCm,
  formatSizeCm,
  getPhysicalWidthPresetsCm,
  maskEmail,
  maxStencilWidthCm,
  widthCmToScalePct,
} from '@/lib/stencilMetrics';

describe('stencilMetrics & PII masking', () => {
  it('computes physical dimensions and presets for 576px reference canvas', () => {
    expect(DOTS_PER_CM).toBe(80);
    expect(maxStencilWidthCm()).toBe(7.2);

    const full = computePhysicalSizeCm(576, 768, 100);
    expect(full.widthCm).toBeCloseTo(7.2, 2);
    expect(full.heightCm).toBeCloseTo(9.6, 2);
    expect(formatCm(7.2)).toBe('7,2');
    expect(formatSizeCm(full.widthCm, full.heightCm)).toBe('7,2 × 9,6 cm');

    expect(getPhysicalWidthPresetsCm().map((p) => p.label)).toEqual([
      '7,2 cm',
      '6,1 cm',
      '5,0 cm',
      '3,6 cm',
    ]);
    expect(widthCmToScalePct(5.0)).toBe(69);
    expect(widthCmToScalePct(15)).toBe(100);
    expect(widthCmToScalePct(0.5)).toBe(25);
  });

  it('classifies ink coverage accurately and masks user email PII', () => {
    expect(classifyInkCoverage(18).label).toBe('Ótimo');
    expect(classifyInkCoverage(30).label).toBe('Médio');
    expect(classifyInkCoverage(45).level).toBe('heavy');

    expect(maskEmail('maria@studio.com')).toBe('m***@studio.com');
    expect(maskEmail('lucas.silva@tattoo.br')).toBe('l***@tattoo.br');
  });
});
