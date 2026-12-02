import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { HomeCapture } from '@/features/capture/HomeCapture';
import { buildSampleFile, STUDIO_DEMO_SAMPLES } from '@/lib/demoSamples';

describe('HomeCapture showcase gallery', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('renders 3 real tattoo photo samples and loads sample file via fetch', async () => {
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
    expect(screen.getByText('Tattoos reais · 6 estilos')).toBeInTheDocument();

    for (const sample of STUDIO_DEMO_SAMPLES) {
      const img = screen.getByAltText(sample.alt);
      expect(img).toHaveAttribute('src', sample.imageUrl);
    }

    const sampleBtn = screen.getByLabelText(
      'Testar exemplo Leão P&B (Realismo P&B)'
    );
    expect(sampleBtn).toBeInTheDocument();
    expect(screen.getByText('Rosa & Adaga')).toBeInTheDocument();
    expect(screen.getByText('Mandala Fine')).toBeInTheDocument();

    fireEvent.click(sampleBtn);
    expect(onSelectSample).toHaveBeenCalledWith(STUDIO_DEMO_SAMPLES[0]);

    const jpegBlob = new Blob([new Uint8Array([0xff, 0xd8, 0xff, 0xd9])], {
      type: 'image/jpeg',
    });
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      blob: () => Promise.resolve(jpegBlob),
    });
    vi.stubGlobal('fetch', fetchMock);

    const fetched = await buildSampleFile('lion-realism');
    expect(fetchMock).toHaveBeenCalledWith('/samples/lion-realism.jpg');
    expect(fetched.name).toBe('exemplo-leao-realismo.jpg');
    expect(fetched.type).toBe('image/jpeg');
    expect(fetched.size).toBeGreaterThan(0);

    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')));
    const fallback = await buildSampleFile('lion-realism');
    expect(fallback.type).toBe('image/png');
    expect(fallback.size).toBeGreaterThan(0);
  });
});
