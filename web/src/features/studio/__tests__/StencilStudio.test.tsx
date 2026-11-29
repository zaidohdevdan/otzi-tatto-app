import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { StencilStudio } from '@/features/studio/StencilStudio';
import * as stencilExport from '@/lib/stencilExport';
import { StencilParams, StencilResult } from '@/lib/types';

vi.mock('@/lib/stencilExport', () => ({
  StencilExportError: class StencilExportError extends Error {},
  downloadStencilBlob: vi.fn(() => 'otzi-decalque-job-1.png'),
  shareStencilBlob: vi.fn(async () => 'shared'),
}));

const STENCIL: StencilResult = {
  jobId: 'job-1',
  previewUrl: 'blob:http://127.0.0.1/stencil-1',
  blob: new Blob(['png'], { type: 'image/png' }),
  widthPx: 576,
  heightPx: 768,
  processingMs: 140,
  algorithm: 'studio_line',
  inkCoveragePct: 19,
  tier: 'plus',
  locked: false,
};

const PARAMS: StencilParams = {
  threshold: 0,
  invert: false,
  mode: 'studio_line',
  rotateDeg: 0,
  removeBg: false,
  scalePct: 100,
  strokeWidth: 0,
  crop: null,
  mirror: false,
  eraseStrokes: [],
};

describe('StencilStudio darkroom workbench', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('toggles Before/After compare slider, Carbono Roxo surface, zoom, AI extract, AI remove-bg, and export actions', async () => {
    const onChangeParams = vi.fn();
    const onExtractAI = vi.fn();
    const onRemoveBgAI = vi.fn();
    const onOpenCrop = vi.fn();

    render(
      <StencilStudio
        originalUrl="blob:http://127.0.0.1/original"
        stencil={STENCIL}
        params={PARAMS}
        loading={false}
        aiExtracting={false}
        hasAiCache={false}
        planTier="plus"
        user={{ id: 'usr_1', name: 'Lucas', email: 'lucas@otzi.test' }}
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={vi.fn()}
        onExtractAI={onExtractAI}
        onRemoveBgAI={onRemoveBgAI}
        onUseOriginal={vi.fn()}
        onOpenPaywall={vi.fn()}
        onOpenAuth={vi.fn()}
        onOpenSac={vi.fn()}
        onOpenCrop={onOpenCrop}
        onRetake={vi.fn()}
      />
    );

    fireEvent.click(screen.getByLabelText('Recortar foto livremente'));
    expect(onOpenCrop).toHaveBeenCalledTimes(1);

    expect(screen.getByText('LINEART')).toBeInTheDocument();
    expect(screen.getByText('7,2 × 9,6 cm')).toBeInTheDocument();
    expect(screen.getByText('19% tinta · Ótimo')).toBeInTheDocument();

    // Activate Carbono Roxo surface preview
    fireEvent.click(screen.getByText('Carbono Roxo'));
    expect(screen.getByTestId('stencil-canvas').className).toContain(
      'bg-[#f4f0fb]'
    );

    // Toggle Before/After GPU clip-path comparison slider and verify focus-aware blur on labels
    fireEvent.click(screen.getByText('Antes/Depois'));
    const compareBox = screen.getByTestId('before-after-compare');
    expect(compareBox).toBeInTheDocument();

    compareBox.getBoundingClientRect = () =>
      ({
        left: 0,
        width: 200,
        top: 0,
        height: 200,
        right: 200,
        bottom: 200,
      }) as DOMRect;
    (compareBox as HTMLElement).setPointerCapture = vi.fn();
    (compareBox as HTMLElement).hasPointerCapture = vi.fn(() => false);
    (compareBox as HTMLElement).releasePointerCapture = vi.fn();

    // Near center (55%): both Decalque and Original stay in focus
    expect(screen.getByTestId('compare-label-decalque')).toHaveAttribute(
      'data-focused',
      'true'
    );
    expect(screen.getByTestId('compare-label-original')).toHaveAttribute(
      'data-focused',
      'true'
    );

    // Dragged right (90% Decalque): Original blurs out of focus while staying visible
    fireEvent.pointerDown(compareBox, { clientX: 180, pointerId: 1 });
    expect(screen.getByTestId('compare-label-decalque')).toHaveAttribute(
      'data-focused',
      'true'
    );
    expect(screen.getByTestId('compare-label-original')).toHaveAttribute(
      'data-focused',
      'false'
    );

    // Dragged left (10% Decalque / 90% Original): Decalque blurs out of focus
    fireEvent.pointerMove(compareBox, { clientX: 20, pointerId: 1 });
    expect(screen.getByTestId('compare-label-decalque')).toHaveAttribute(
      'data-focused',
      'false'
    );
    expect(screen.getByTestId('compare-label-original')).toHaveAttribute(
      'data-focused',
      'true'
    );

    // Switch style
    fireEvent.click(screen.getByLabelText('Refino Blackwork'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...PARAMS,
      mode: 'blackwork',
    });

    // Trigger 1-tap AI extraction and AI background removal
    fireEvent.click(screen.getByLabelText('Extrair arte da pele com IA'));
    expect(onExtractAI).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByLabelText('Remover fundo com IA'));
    expect(onRemoveBgAI).toHaveBeenCalledTimes(1);

    // Download and share PNG
    fireEvent.click(screen.getByLabelText('Baixar imagem PNG'));
    expect(stencilExport.downloadStencilBlob).toHaveBeenCalledWith(
      STENCIL.blob,
      'job-1'
    );

    fireEvent.click(screen.getByLabelText('Compartilhar imagem refinada'));
    expect(stencilExport.shareStencilBlob).toHaveBeenCalledWith(
      STENCIL.blob,
      'job-1'
    );
  });

  it('allows previewing all styles in Demo tier while locking clean PNG export behind paywall', () => {
    const onChangeParams = vi.fn();
    const onOpenPaywall = vi.fn();

    render(
      <StencilStudio
        originalUrl="blob:http://127.0.0.1/original"
        stencil={{ ...STENCIL, tier: 'demo', locked: true }}
        params={PARAMS}
        loading={false}
        aiExtracting={false}
        hasAiCache={false}
        planTier="demo"
        user={null}
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={vi.fn()}
        onExtractAI={vi.fn()}
        onUseOriginal={vi.fn()}
        onOpenPaywall={onOpenPaywall}
        onOpenAuth={vi.fn()}
        onOpenSac={vi.fn()}
        onRetake={vi.fn()}
      />
    );

    fireEvent.click(screen.getByLabelText('Refino Blackwork'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...PARAMS,
      mode: 'blackwork',
    });
    expect(onOpenPaywall).not.toHaveBeenCalled();

    fireEvent.click(screen.getByLabelText('Baixar imagem PNG'));
    expect(stencilExport.downloadStencilBlob).not.toHaveBeenCalled();
    expect(onOpenPaywall).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByLabelText('Compartilhar imagem refinada'));
    expect(stencilExport.shareStencilBlob).not.toHaveBeenCalled();
    expect(onOpenPaywall).toHaveBeenCalledTimes(2);

    // Demo lock strip stays docked outside Before/After compare and Eraser overlays
    const demoStrip = screen.getByTestId('demo-lock-strip');
    expect(demoStrip).toBeInTheDocument();
    expect(screen.getByText('Prévia Demo · Destravar PNG')).toBeInTheDocument();

    fireEvent.click(screen.getByText('Antes/Depois'));
    const compareBox = screen.getByTestId('before-after-compare');
    expect(compareBox).not.toContainElement(demoStrip);
    expect(screen.getByTestId('compare-label-original')).toBeInTheDocument();

    fireEvent.click(screen.getByText('Borracha'));
    expect(screen.getByText('Arraste para apagar')).toBeInTheDocument();
    expect(screen.getByTestId('demo-lock-strip')).toBeInTheDocument();
  });

  it('selects Mapa Sombra style and renders fallback badge when generative AI falls back to local isolation', () => {
    const onChangeParams = vi.fn();

    render(
      <StencilStudio
        originalUrl="blob:http://127.0.0.1/original"
        stencil={{
          ...STENCIL,
          aiExtracted: true,
          aiProvider: 'gemini_vision',
          aiFallback: true,
        }}
        params={PARAMS}
        loading={false}
        aiExtracting={false}
        hasAiCache={true}
        planTier="pro"
        user={{ id: 'usr_1', name: 'Lucas', email: 'lucas@otzi.test' }}
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={vi.fn()}
        onExtractAI={vi.fn()}
        onUseOriginal={vi.fn()}
        onOpenPaywall={vi.fn()}
        onOpenAuth={vi.fn()}
        onOpenSac={vi.fn()}
        onRetake={vi.fn()}
      />
    );

    expect(
      screen.getByText('Isolamento local (cota IA atingida)')
    ).toBeInTheDocument();

    fireEvent.click(screen.getByLabelText('Refino Mapa Sombra'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...PARAMS,
      mode: 'shading_map',
    });
  });

  it('supports Original colored view without threshold slider and keeps Extract Skin available after Remove Bg', () => {
    const onExtractAI = vi.fn();
    const onUseOriginal = vi.fn();

    render(
      <StencilStudio
        originalUrl="blob:http://127.0.0.1/original"
        stencil={{
          ...STENCIL,
          algorithm: 'original',
          aiExtracted: false,
          bgRemoved: true,
          aiProvider: 'gemini',
        }}
        params={{ ...PARAMS, mode: 'original' }}
        loading={false}
        aiExtracting={false}
        hasAiCache={false}
        hasBgCache={true}
        planTier="pro"
        user={{ id: 'usr_1', name: 'Lucas', email: 'lucas@otzi.test' }}
        error={null}
        onChangeParams={vi.fn()}
        onCommitThreshold={vi.fn()}
        onExtractAI={onExtractAI}
        onRemoveBgAI={vi.fn()}
        onUseOriginal={onUseOriginal}
        onOpenPaywall={vi.fn()}
        onOpenAuth={vi.fn()}
        onOpenSac={vi.fn()}
        onRetake={vi.fn()}
      />
    );

    expect(screen.getByText('ORIGINAL')).toBeInTheDocument();
    expect(screen.getByText('Fundo removido (IA)')).toBeInTheDocument();
    expect(screen.queryByRole('slider')).not.toBeInTheDocument();

    fireEvent.click(screen.getByLabelText('Extrair arte da pele com IA'));
    expect(onExtractAI).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole('button', { name: 'Ver original' }));
    expect(onUseOriginal).toHaveBeenCalledTimes(1);
  });
});
