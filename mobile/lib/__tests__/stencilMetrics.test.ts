import {
  classifyInkCoverage,
  computePhysicalSizeCm,
  DOTS_PER_CM,
  formatCm,
  formatSizeCm,
  getPhysicalWidthPresetsCm,
  maxPrintableWidthCm,
  widthCmToScalePct,
} from '@/lib/stencilMetrics';

describe('stencilMetrics', () => {
  it('computes max printable widths in cm for 58mm and 80mm thermal rolls', () => {
    expect(DOTS_PER_CM).toBe(80);
    expect(maxPrintableWidthCm(58)).toBe(4.8);
    expect(maxPrintableWidthCm(80)).toBe(7.2);
  });

  it('converts px + scalePct into physical cm dimensions and formats pt-BR decimals', () => {
    const full = computePhysicalSizeCm(384, 512, 100);
    expect(full.widthCm).toBeCloseTo(4.8, 2);
    expect(full.heightCm).toBeCloseTo(6.4, 2);
    expect(formatCm(4.8)).toBe('4,8');
    expect(formatSizeCm(full.widthCm, full.heightCm)).toBe('4,8 × 6,4 cm');

    const scaled = computePhysicalSizeCm(384, 360, 70);
    expect(scaled.widthCm).toBeCloseTo(3.36, 2);
    expect(scaled.heightCm).toBeCloseTo(4.5, 2);
  });

  it('builds physical width presets and converts cm back to clamped scalePct', () => {
    expect(getPhysicalWidthPresetsCm(58)).toEqual([
      { scalePct: 100, widthCm: 4.8, label: '4,8 cm' },
      { scalePct: 85, widthCm: 4.1, label: '4,1 cm' },
      { scalePct: 70, widthCm: 3.4, label: '3,4 cm' },
      { scalePct: 50, widthCm: 2.4, label: '2,4 cm' },
    ]);
    expect(getPhysicalWidthPresetsCm(80).map((p) => p.label)).toEqual([
      '7,2 cm',
      '6,1 cm',
      '5,0 cm',
      '3,6 cm',
    ]);

    expect(widthCmToScalePct(3.4, 58)).toBe(71);
    expect(widthCmToScalePct(10, 58)).toBe(100);
    expect(widthCmToScalePct(0.5, 58)).toBe(25);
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
