import React from 'react';
import {
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react-native';
import { PreviewScreen } from '@/features/preview/PreviewScreen';
import * as stencilExport from '@/lib/stencilExport';
import { StencilMode, StencilParams, StencilResult } from '@/lib/types';

jest.mock('@/lib/stencilExport', () => {
  const actual = jest.requireActual('@/lib/stencilExport');
  return {
    ...actual,
    shareStencilImage: jest.fn(),
    downloadStencilImage: jest.fn(),
  };
});

const SAMPLE_STENCIL: StencilResult = {
  jobId: 'job-42',
  previewUri: 'data:image/png;base64,AAAA',
  widthPx: 384,
  heightPx: 512,
  processingMs: 180,
  algorithm: 'studio_line',
};

const DEFAULT_PARAMS: StencilParams = {
  threshold: 0,
  invert: false,
  printerWidthMm: 58,
  mode: 'studio_line',
};

describe('PreviewScreen', () => {
  beforeEach(() => {
    jest.clearAllMocks();
  });

  it('renders studio loading state copy', async () => {
    await render(
      <PreviewScreen
        stencil={null}
        params={DEFAULT_PARAMS}
        loading
        error={null}
        onChangeParams={jest.fn()}
        onCommitThreshold={jest.fn()}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    expect(screen.getByText('Preparando refino…')).toBeTruthy();
  });

  it('switches across all 6 studio refinement styles and updates slider labels', async () => {
    const onChangeParams = jest.fn();

    const { rerender } = await render(
      <PreviewScreen
        stencil={SAMPLE_STENCIL}
        params={DEFAULT_PARAMS}
        loading={false}
        planTier="plus"
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={jest.fn()}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    expect(screen.getByText('LINEART')).toBeTruthy();
    expect(screen.getByText('Detalhe do traço')).toBeTruthy();

    const styles: {
      mode: StencilMode;
      a11y: string;
      header: string;
      slider: string;
    }[] = [
      {
        mode: 'bw_realism',
        a11y: 'Refino Realismo P&B',
        header: 'REALISMO P&B',
        slider: 'Profundidade tonal',
      },
      {
        mode: 'color_realism',
        a11y: 'Refino Realismo Colorido',
        header: 'REALISMO COLORIDO',
        slider: 'Contraste e vivacidade',
      },
      {
        mode: 'stipple',
        a11y: 'Refino Pontilhado',
        header: 'PONTILHADO',
        slider: 'Densidade do pontilhado',
      },
      {
        mode: 'blackwork',
        a11y: 'Refino Blackwork',
        header: 'BLACKWORK',
        slider: 'Peso do preto',
      },
      {
        mode: 'dotwork',
        a11y: 'Refino Dotwork',
        header: 'DOTWORK',
        slider: 'Leveza dos pontos',
      },
    ];

    for (const tc of styles) {
      await fireEvent.press(screen.getByLabelText(tc.a11y));
      expect(onChangeParams).toHaveBeenCalledWith({
        ...DEFAULT_PARAMS,
        mode: tc.mode,
      });

      await rerender(
        <PreviewScreen
          stencil={SAMPLE_STENCIL}
          params={{ ...DEFAULT_PARAMS, mode: tc.mode }}
          loading={false}
          planTier="plus"
          error={null}
          onChangeParams={onChangeParams}
          onCommitThreshold={jest.fn()}
          onRetake={jest.fn()}
          onPrint={jest.fn()}
        />
      );
      expect(screen.getByText(tc.header)).toBeTruthy();
      expect(screen.getByText(tc.slider)).toBeTruthy();
    }
  });

  it('triggers 1-tap Extrair arte da pele directly on preview and toggles back to original', async () => {
    const onExtractAI = jest.fn();
    const onUseOriginal = jest.fn();

    const { rerender } = await render(
      <PreviewScreen
        stencil={SAMPLE_STENCIL}
        params={DEFAULT_PARAMS}
        loading={false}
        aiExtracting={false}
        hasAiCache={false}
        error={null}
        onChangeParams={jest.fn()}
        onCommitThreshold={jest.fn()}
        onExtractAI={onExtractAI}
        onUseOriginal={onUseOriginal}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    await fireEvent.press(screen.getByLabelText('Extrair arte da pele com IA'));
    expect(onExtractAI).toHaveBeenCalledTimes(1);

    await rerender(
      <PreviewScreen
        stencil={SAMPLE_STENCIL}
        params={DEFAULT_PARAMS}
        loading
        aiExtracting
        hasAiCache={false}
        error={null}
        onChangeParams={jest.fn()}
        onCommitThreshold={jest.fn()}
        onExtractAI={onExtractAI}
        onUseOriginal={onUseOriginal}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );
    expect(screen.getByText('Isolando tatuagem da pele (IA)…')).toBeTruthy();

    await rerender(
      <PreviewScreen
        stencil={{ ...SAMPLE_STENCIL, aiExtracted: true, aiProvider: 'qwen' }}
        params={DEFAULT_PARAMS}
        loading={false}
        aiExtracting={false}
        hasAiCache
        error={null}
        onChangeParams={jest.fn()}
        onCommitThreshold={jest.fn()}
        onExtractAI={onExtractAI}
        onUseOriginal={onUseOriginal}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );
    expect(screen.getByText('Arte isolada · IA')).toBeTruthy();
    await fireEvent.press(
      screen.getByLabelText('Voltar para foto original sem IA')
    );
    expect(onUseOriginal).toHaveBeenCalledTimes(1);
  });

  it('triggers paper width, retake, print, share, download and Ajustes tools', async () => {
    (stencilExport.shareStencilImage as jest.Mock).mockResolvedValue(undefined);
    (stencilExport.downloadStencilImage as jest.Mock).mockResolvedValue(
      'saved'
    );

    const onChangeParams = jest.fn();
    const onRetake = jest.fn();
    const onPrint = jest.fn();

    await render(
      <PreviewScreen
        stencil={SAMPLE_STENCIL}
        params={DEFAULT_PARAMS}
        loading={false}
        planTier="plus"
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={jest.fn()}
        onRetake={onRetake}
        onPrint={onPrint}
      />
    );

    await fireEvent.press(screen.getByText('80mm'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...DEFAULT_PARAMS,
      printerWidthMm: 80,
    });

    await fireEvent.press(screen.getByText('Ajustes'));
    await fireEvent.press(screen.getByText('Inverter cores'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...DEFAULT_PARAMS,
      invert: true,
    });

    await fireEvent.press(screen.getByText('Espelhar'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...DEFAULT_PARAMS,
      mirror: true,
    });

    await fireEvent.press(screen.getByText('Compartilhar'));
    await waitFor(() => {
      expect(stencilExport.shareStencilImage).toHaveBeenCalledWith(
        SAMPLE_STENCIL.previewUri,
        SAMPLE_STENCIL.jobId
      );
    });

    await fireEvent.press(screen.getByText('Baixar'));
    await waitFor(() => {
      expect(stencilExport.downloadStencilImage).toHaveBeenCalledWith(
        SAMPLE_STENCIL.previewUri,
        SAMPLE_STENCIL.jobId
      );
      expect(screen.getByText('Arte salva na galeria.')).toBeTruthy();
    });

    await fireEvent.press(screen.getByText('Refazer'));
    expect(onRetake).toHaveBeenCalledTimes(1);

    await fireEvent.press(screen.getByText('Imprimir'));
    expect(onPrint).toHaveBeenCalledTimes(1);
  });

  it('displays error banner when downloading stencil fails', async () => {
    (stencilExport.downloadStencilImage as jest.Mock).mockRejectedValue(
      new stencilExport.StencilExportError(
        'Não foi possível salvar na galeria. No Expo Go, use "Compartilhar" para salvar a imagem.'
      )
    );

    await render(
      <PreviewScreen
        stencil={SAMPLE_STENCIL}
        params={DEFAULT_PARAMS}
        loading={false}
        planTier="plus"
        error={null}
        onChangeParams={jest.fn()}
        onCommitThreshold={jest.fn()}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    await fireEvent.press(screen.getByText('Baixar'));
    await waitFor(() => {
      expect(
        screen.getByText(
          'Não foi possível salvar na galeria. No Expo Go, use "Compartilhar" para salvar a imagem.'
        )
      ).toBeTruthy();
    });
  });

  it('displays physical size in cm and ink coverage warning on thermal line modes', async () => {
    const onChangeParams = jest.fn();

    const { rerender } = await render(
      <PreviewScreen
        stencil={{ ...SAMPLE_STENCIL, inkCoveragePct: 18 }}
        params={{ ...DEFAULT_PARAMS, scalePct: 100 }}
        loading={false}
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={jest.fn()}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    expect(screen.getByText(/4,8 × 6,4 cm/)).toBeTruthy();
    expect(screen.getByText('18% tinta · Ótimo')).toBeTruthy();

    await fireEvent.press(screen.getByText('Ajustes'));
    await fireEvent.press(screen.getByText('3,4 cm'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...DEFAULT_PARAMS,
      scalePct: 70,
    });

    await fireEvent.press(screen.getByLabelText('Diminuir largura em 0,5 cm'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...DEFAULT_PARAMS,
      scalePct: 90,
    });

    await rerender(
      <PreviewScreen
        stencil={{ ...SAMPLE_STENCIL, inkCoveragePct: 44 }}
        params={{ ...DEFAULT_PARAMS, scalePct: 100 }}
        loading={false}
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={jest.fn()}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );
    expect(screen.getByText('44% tinta · Pesado')).toBeTruthy();
    expect(
      screen.getByText(
        'Cobertura de tinta alta (> 38%): risco de borrar na pele. Experimente Lineart/Dotwork ou reduza o detalhe.'
      )
    ).toBeTruthy();
  });

  it('activates Borracha, calibrates tip size, draws strokes, and supports Desfazer and Limpar', async () => {
    const onChangeParams = jest.fn();

    const { rerender } = await render(
      <PreviewScreen
        stencil={SAMPLE_STENCIL}
        params={{ ...DEFAULT_PARAMS, eraseStrokes: [] }}
        loading={false}
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={jest.fn()}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    await fireEvent.press(screen.getByText('Ajustes'));
    await fireEvent.press(screen.getByLabelText('Abrir ferramenta borracha'));

    expect(screen.getByText('Ponta da borracha')).toBeTruthy();
    expect(screen.getAllByText('3,0 mm').length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText('Arraste na imagem para apagar')).toBeTruthy();

    await fireEvent.press(screen.getByLabelText('Ponta 6,0 milímetros'));
    expect(screen.getAllByText('6,0 mm').length).toBeGreaterThanOrEqual(2);

    const tipSlider = screen.getByTestId('eraser-tip-slider');
    await fireEvent(tipSlider, 'valueChange', 9.5);
    await fireEvent(tipSlider, 'slidingComplete', 9.5);
    expect(screen.getByText('9,5 mm')).toBeTruthy();

    const canvas = screen.getByTestId('stencil-canvas');
    await fireEvent(canvas, 'layout', {
      nativeEvent: { layout: { width: 300, height: 400 } },
    });

    const touchLayer = screen.getByTestId('eraser-touch-layer');
    await fireEvent(touchLayer, 'responderGrant', {
      nativeEvent: { locationX: 75, locationY: 100 },
    });
    await fireEvent(touchLayer, 'responderMove', {
      nativeEvent: { locationX: 225, locationY: 300 },
    });
    await fireEvent(touchLayer, 'responderRelease');

    expect(onChangeParams).toHaveBeenCalledWith({
      ...DEFAULT_PARAMS,
      eraseStrokes: [
        {
          radius: Number((9.5 / 2 / 48).toFixed(5)),
          points: [
            { x: 0.25, y: 0.25 },
            { x: 0.75, y: 0.75 },
          ],
        },
      ],
    });

    const committedStrokes = [
      {
        radius: 0.09896,
        points: [
          { x: 0.25, y: 0.25 },
          { x: 0.75, y: 0.75 },
        ],
      },
      {
        radius: 0.05,
        points: [{ x: 0.5, y: 0.5 }],
      },
    ];

    await rerender(
      <PreviewScreen
        stencil={SAMPLE_STENCIL}
        params={{ ...DEFAULT_PARAMS, eraseStrokes: committedStrokes }}
        loading={false}
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={jest.fn()}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    expect(screen.getByText('· 2 traços')).toBeTruthy();

    await fireEvent.press(screen.getByText('Desfazer'));
    expect(onChangeParams).toHaveBeenLastCalledWith({
      ...DEFAULT_PARAMS,
      eraseStrokes: [committedStrokes[0]],
    });

    await fireEvent.press(screen.getByText('Limpar'));
    expect(onChangeParams).toHaveBeenLastCalledWith({
      ...DEFAULT_PARAMS,
      eraseStrokes: [],
    });

    await fireEvent.press(screen.getByText('Concluir'));
    expect(screen.getByText('Espelhar')).toBeTruthy();
  });

  it('locks premium styles, download, share, and print in Demo tier and opens paywall', async () => {
    const onChangeParams = jest.fn();
    const onOpenPaywall = jest.fn();
    const onPrint = jest.fn();

    await render(
      <PreviewScreen
        stencil={{ ...SAMPLE_STENCIL, tier: 'demo', locked: true }}
        params={DEFAULT_PARAMS}
        loading={false}
        planTier="demo"
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={jest.fn()}
        onOpenPaywall={onOpenPaywall}
        onRetake={jest.fn()}
        onPrint={onPrint}
      />
    );

    expect(
      screen.getByText('MODO DEMO · Imagem protegida — Toque para liberar')
    ).toBeTruthy();

    await fireEvent.press(screen.getByLabelText('Refino Blackwork'));
    expect(onChangeParams).not.toHaveBeenCalled();
    expect(onOpenPaywall).toHaveBeenCalledTimes(1);

    await fireEvent.press(screen.getByText('Baixar'));
    expect(stencilExport.downloadStencilImage).not.toHaveBeenCalled();
    expect(onOpenPaywall).toHaveBeenCalledTimes(2);

    await fireEvent.press(screen.getByText('Compartilhar'));
    expect(stencilExport.shareStencilImage).not.toHaveBeenCalled();
    expect(onOpenPaywall).toHaveBeenCalledTimes(3);

    await fireEvent.press(screen.getByText('Imprimir'));
    expect(onPrint).not.toHaveBeenCalled();
    expect(onOpenPaywall).toHaveBeenCalledTimes(4);
  });

  it('displays Pro HD extraction copy and HD badge, plus Pro upsell on Plus tier', async () => {
    const onOpenPaywall = jest.fn();

    const { rerender } = await render(
      <PreviewScreen
        stencil={{ ...SAMPLE_STENCIL, tier: 'plus', locked: false }}
        params={DEFAULT_PARAMS}
        loading={false}
        planTier="plus"
        error={null}
        onChangeParams={jest.fn()}
        onCommitThreshold={jest.fn()}
        onExtractAI={jest.fn()}
        onUseOriginal={jest.fn()}
        onOpenPaywall={onOpenPaywall}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    await fireEvent.press(
      screen.getByLabelText('Desbloquear IA HD no plano Pro')
    );
    expect(onOpenPaywall).toHaveBeenCalledTimes(1);

    await rerender(
      <PreviewScreen
        stencil={{
          ...SAMPLE_STENCIL,
          tier: 'pro',
          locked: false,
          aiExtracted: true,
          hdExtracted: true,
        }}
        params={DEFAULT_PARAMS}
        loading={false}
        planTier="pro"
        error={null}
        onChangeParams={jest.fn()}
        onCommitThreshold={jest.fn()}
        onExtractAI={jest.fn()}
        onUseOriginal={jest.fn()}
        onOpenPaywall={onOpenPaywall}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    expect(screen.getByText('Arte isolada · IA HD Pro')).toBeTruthy();
    expect(screen.getByText('Arte isolada em HD Pro')).toBeTruthy();

    await rerender(
      <PreviewScreen
        stencil={{ ...SAMPLE_STENCIL, tier: 'pro', locked: false }}
        params={DEFAULT_PARAMS}
        loading={false}
        planTier="pro"
        error={null}
        onChangeParams={jest.fn()}
        onCommitThreshold={jest.fn()}
        onExtractAI={jest.fn()}
        onUseOriginal={jest.fn()}
        onOpenPaywall={onOpenPaywall}
        onRetake={jest.fn()}
        onPrint={jest.fn()}
      />
    );

    expect(screen.getByText('Extrair arte da pele (IA HD Pro)')).toBeTruthy();
    expect(screen.getByText('HD Pro')).toBeTruthy();
  });
});
