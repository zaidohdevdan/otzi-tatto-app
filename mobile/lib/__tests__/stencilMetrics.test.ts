import {
  classifyInkCoverage,
  computePhysicalSizeCm,
  DOTS_PER_CM,
  formatCm,
  formatSizeCm,
  getPhysicalWidthPresetsCm,
  maxStencilWidthCm,
  widthCmToScalePct,
} from '@/lib/stencilMetrics';

describe('stencilMetrics', () => {
  it('exposes standard stencil width in cm for 576px reference resolution', () => {
    expect(DOTS_PER_CM).toBe(80);
    expect(maxStencilWidthCm()).toBe(7.2);
  });

  it('converts px + scalePct into physical cm dimensions and formats pt-BR decimals', () => {
    const full = computePhysicalSizeCm(576, 768, 100);
    expect(full.widthCm).toBeCloseTo(7.2, 2);
    expect(full.heightCm).toBeCloseTo(9.6, 2);
    expect(formatCm(7.2)).toBe('7,2');
    expect(formatSizeCm(full.widthCm, full.heightCm)).toBe('7,2 × 9,6 cm');

    const scaled = computePhysicalSizeCm(576, 360, 70);
    expect(scaled.widthCm).toBeCloseTo(5.04, 2);
    expect(scaled.heightCm).toBeCloseTo(4.5, 2);
  });

  it('builds physical width presets and converts cm back to clamped scalePct', () => {
    expect(getPhysicalWidthPresetsCm()).toEqual([
      { scalePct: 100, widthCm: 7.2, label: '7,2 cm' },
      { scalePct: 85, widthCm: 6.1, label: '6,1 cm' },
      { scalePct: 70, widthCm: 5.0, label: '5,0 cm' },
      { scalePct: 50, widthCm: 3.6, label: '3,6 cm' },
    ]);

    expect(widthCmToScalePct(5.0)).toBe(69);
    expect(widthCmToScalePct(10)).toBe(100);
    expect(widthCmToScalePct(0.5)).toBe(25);
  });

  it('classifies ink coverage into Ótimo / Médio / Pesado bands', () => {
    expect(classifyInkCoverage(18)).toEqual({
      level: 'ideal',
      label: 'Ótimo',
      variant: 'success',
    });
    expect(classifyInkCoverage(25)).toEqual({
      level: 'ideal',
      label: 'Ótimo',
      variant: 'success',
    });
    expect(classifyInkCoverage(32)).toEqual({
      level: 'moderate',
      label: 'Médio',
      variant: 'warning',
    });
    expect(classifyInkCoverage(44)).toEqual({
      level: 'heavy',
      label: 'Pesado',
      variant: 'error',
      warningMessage:
        'Cobertura de tinta alta (> 38%): risco de borrar na pele. Experimente Lineart/Dotwork ou reduza o detalhe.',
    });
  });
});
