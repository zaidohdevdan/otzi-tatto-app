import React from 'react';
import {
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react-native';
import { PrintScreen } from '@/features/print/PrintScreen';
import * as printAdapter from '@/features/print/printAdapter';
import { StencilResult } from '@/lib/types';

jest.mock('@/features/print/printAdapter', () => {
  const actual = jest.requireActual('@/features/print/printAdapter');
  return {
    ...actual,
    getLastUsedPrinter: jest.fn(),
    listPairedPrinters: jest.fn(),
    printStencilRaster: jest.fn(),
  };
});

const SAMPLE_STENCIL: StencilResult = {
  jobId: 'job-99',
  previewUri: 'data:image/png;base64,AAAA',
  widthPx: 384,
  heightPx: 512,
  processingMs: 150,
  algorithm: 'studio_line',
};

describe('PrintScreen', () => {
  beforeEach(() => {
    jest.clearAllMocks();
    (printAdapter.getLastUsedPrinter as jest.Mock).mockReturnValue(null);
  });

  it('lists paired printers, prints stencil and shows success with reprint option', async () => {
    (printAdapter.listPairedPrinters as jest.Mock).mockResolvedValue([
      {
        id: 'p-1',
        name: 'Térmica 58mm',
        address: 'AA:BB:CC:DD:EE:FF',
        lastUsed: true,
      },
    ]);
    (printAdapter.printStencilRaster as jest.Mock).mockImplementation(
      async (_printer, _uri, _width, onProgress: (p: number) => void) => {
        onProgress(55);
        onProgress(100);
      }
    );

    const onDone = jest.fn();
    await render(
      <PrintScreen
        stencil={SAMPLE_STENCIL}
        onBackToPreview={jest.fn()}
        onDone={onDone}
      />
    );

    await waitFor(() => {
      expect(screen.getByText('Térmica 58mm')).toBeTruthy();
      expect(screen.getByText('Última usada')).toBeTruthy();
    });

    await fireEvent.press(screen.getByText('Imprimir agora'));

    await waitFor(() => {
      expect(printAdapter.printStencilRaster).toHaveBeenCalledWith(
        expect.objectContaining({ address: 'AA:BB:CC:DD:EE:FF' }),
        SAMPLE_STENCIL.previewUri,
        SAMPLE_STENCIL.widthPx,
        expect.any(Function)
      );
      expect(screen.getByText('Decalque impresso')).toBeTruthy();
      expect(screen.getByText('Reimprimir')).toBeTruthy();
    });

    await fireEvent.press(screen.getByText('Nova arte'));
    expect(onDone).toHaveBeenCalledTimes(1);
  });

  it('shows error message and retry button when printer fails', async () => {
    (printAdapter.listPairedPrinters as jest.Mock).mockResolvedValue([
      {
        id: 'p-1',
        name: 'Térmica 58mm',
        address: 'AA:BB:CC:DD:EE:FF',
      },
    ]);
    (printAdapter.printStencilRaster as jest.Mock).mockRejectedValue(
      new printAdapter.PrintAdapterError(
        'OUT_OF_PAPER',
        'Papel da impressora acabou. Recarregue a bobina e tente novamente.'
      )
    );

    const onBackToPreview = jest.fn();
    await render(
      <PrintScreen
        stencil={SAMPLE_STENCIL}
        onBackToPreview={onBackToPreview}
        onDone={jest.fn()}
      />
    );

    await waitFor(() => {
      expect(screen.getByText('Térmica 58mm')).toBeTruthy();
    });

    await fireEvent.press(screen.getByText('Imprimir agora'));

    await waitFor(() => {
      expect(screen.getByText('Falha na impressão')).toBeTruthy();
      expect(
        screen.getByText(
          'Papel da impressora acabou. Recarregue a bobina e tente novamente.'
        )
      ).toBeTruthy();
      expect(screen.getByText('Tentar novamente')).toBeTruthy();
    });

    await fireEvent.press(screen.getByText('Voltar ao preview'));
    expect(onBackToPreview).toHaveBeenCalledTimes(1);
  });
});
