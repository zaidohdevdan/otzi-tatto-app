import React from 'react';
import {
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react-native';
import { PreviewScreen } from '@/features/preview/PreviewScreen';
import * as stencilExport from '@/lib/stencilExport';
import { StencilParams, StencilResult } from '@/lib/types';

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
  algorithm: 'otsu',
};

const DEFAULT_PARAMS: StencilParams = {
  threshold: 0,
  invert: false,
  printerWidthMm: 58,
};

describe('PreviewScreen', () => {
  beforeEach(() => {
    jest.clearAllMocks();
  });

  it('renders loading copy without mentioning AI', async () => {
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

    expect(screen.getByText('Preparando decalque…')).toBeTruthy();
  });

  it('triggers invert, paper width, retake, print, share and download actions', async () => {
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
        error={null}
        onChangeParams={onChangeParams}
        onCommitThreshold={jest.fn()}
        onRetake={onRetake}
        onPrint={onPrint}
      />
    );

    await fireEvent.press(screen.getByText('Inverter cores'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...DEFAULT_PARAMS,
      invert: true,
    });

    await fireEvent.press(screen.getByText('80mm'));
    expect(onChangeParams).toHaveBeenCalledWith({
      ...DEFAULT_PARAMS,
      printerWidthMm: 80,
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
      expect(screen.getByText('Decalque salvo na galeria.')).toBeTruthy();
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
});
