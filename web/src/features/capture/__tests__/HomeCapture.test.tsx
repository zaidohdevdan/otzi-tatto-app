import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { HomeCapture } from '@/features/capture/HomeCapture';
import { buildSampleFile, STUDIO_DEMO_SAMPLES } from '@/lib/demoSamples';

describe('HomeCapture showcase gallery', () => {
  it('renders 3 interactive studio demo samples and notifies on click', async () => {
    const onSelectSample = vi.fn();

    render(
      <HomeCapture
        planTier="demo"
        user={null}
        capturing={false}
        error={null}
        canInstallPwa={false}
        onInstallPwa={vi.fn()}
        onOpenAuth={vi.fn()}
        onOpenPaywall={vi.fn()}
        onOpenSac={vi.fn()}
        onOpenLegal={vi.fn()}
        onSelectFile={vi.fn()}
        onSelectSample={onSelectSample}
      />
    );

    expect(screen.getByText('ATELIÊ')).toBeInTheDocument();
    expect(screen.getByText('ATELIÊ DIGITAL PWA')).toBeInTheDocument();

    const sampleBtn = screen.getByLabelText(
      'Testar exemplo Leão P&B (Realismo P&B)'
    );
    expect(sampleBtn).toBeInTheDocument();
    expect(screen.getByText('Rosa & Adaga')).toBeInTheDocument();
    expect(screen.getByText('Mandala Fine')).toBeInTheDocument();

    fireEvent.click(sampleBtn);
    expect(onSelectSample).toHaveBeenCalledWith(STUDIO_DEMO_SAMPLES[0]);

    const generated = await buildSampleFile('lion-realism');
    expect(generated.type).toBe('image/png');
    expect(generated.size).toBeGreaterThan(0);
  });
});
