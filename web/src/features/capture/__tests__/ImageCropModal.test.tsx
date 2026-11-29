import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ImageCropModal } from '@/features/capture/ImageCropModal';

describe('ImageCropModal interactive crop stage', () => {
  const originalResizeObserver = globalThis.ResizeObserver;
  const originalClientWidth = Object.getOwnPropertyDescriptor(
    HTMLElement.prototype,
    'clientWidth'
  );
  const originalClientHeight = Object.getOwnPropertyDescriptor(
    HTMLElement.prototype,
    'clientHeight'
  );
  const originalGetBCR = HTMLElement.prototype.getBoundingClientRect;

  beforeEach(() => {
    vi.clearAllMocks();
    class MockResizeObserver {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
    globalThis.ResizeObserver =
      MockResizeObserver as unknown as typeof ResizeObserver;

    Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
      configurable: true,
      get() {
        return this.dataset?.testid === 'crop-stage' ? 800 : 0;
      },
    });
    Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
      configurable: true,
      get() {
        return this.dataset?.testid === 'crop-stage' ? 600 : 0;
      },
    });
    HTMLElement.prototype.getBoundingClientRect = function () {
      if (this.dataset?.testid === 'crop-stage') {
        return {
          x: 0,
          y: 0,
          left: 0,
          top: 0,
          right: 800,
          bottom: 600,
          width: 800,
          height: 600,
          toJSON: () => ({}),
        } as DOMRect;
      }
      return {
        x: 0,
        y: 0,
        left: 0,
        top: 0,
        right: 0,
        bottom: 0,
        width: 0,
        height: 0,
        toJSON: () => ({}),
      } as DOMRect;
    };
  });

  afterEach(() => {
    globalThis.ResizeObserver = originalResizeObserver;
    if (originalClientWidth) {
      Object.defineProperty(
        HTMLElement.prototype,
        'clientWidth',
        originalClientWidth
      );
    }
    if (originalClientHeight) {
      Object.defineProperty(
        HTMLElement.prototype,
        'clientHeight',
        originalClientHeight
      );
    }
    HTMLElement.prototype.getBoundingClientRect = originalGetBCR;
  });

  it('mounts crop box and 8 handles inside Radix Portal and applies preset/drag crop', () => {
    const onConfirmCrop = vi.fn();

    render(
      <ImageCropModal
        open={true}
        imageUrl="data:image/png;base64,iVBORw0KGgo="
        imageWidth={1200}
        imageHeight={900}
        onCancel={vi.fn()}
        onUseFull={vi.fn()}
        onConfirmCrop={onConfirmCrop}
      />
    );

    const stage = screen.getByTestId('crop-stage');
    expect(stage).toHaveAttribute('data-cursor-tone', 'light');
    expect(stage.style.cursor).toContain('data:image/svg+xml,');

    expect(screen.getByTestId('crop-box')).toBeInTheDocument();
    expect(screen.getAllByLabelText(/^Ajustar borda /)).toHaveLength(8);

    fireEvent.click(screen.getByRole('button', { name: 'Foco 70%' }));
    fireEvent.click(screen.getByRole('button', { name: /Aplicar recorte/i }));

    expect(onConfirmCrop).toHaveBeenCalledTimes(1);
    expect(onConfirmCrop).toHaveBeenCalledWith(
      { x: 0.15, y: 0.15, width: 0.7, height: 0.7 },
      0
    );
  });

  it('draws a custom crop box via pointer events without collapsing', () => {
    const onConfirmCrop = vi.fn();

    render(
      <ImageCropModal
        open={true}
        imageUrl="data:image/png;base64,iVBORw0KGgo="
        imageWidth={800}
        imageHeight={600}
        onCancel={vi.fn()}
        onUseFull={vi.fn()}
        onConfirmCrop={onConfirmCrop}
      />
    );

    const stage = screen.getByTestId('crop-stage');
    fireEvent.pointerDown(stage, {
      pointerId: 1,
      pointerType: 'mouse',
      button: 0,
      clientX: 160,
      clientY: 120,
    });
    fireEvent.pointerMove(stage, {
      pointerId: 1,
      pointerType: 'mouse',
      clientX: 560,
      clientY: 420,
    });
    fireEvent.pointerUp(stage, {
      pointerId: 1,
      pointerType: 'mouse',
      clientX: 560,
      clientY: 420,
    });

    fireEvent.click(screen.getByRole('button', { name: /Aplicar recorte/i }));
    expect(onConfirmCrop).toHaveBeenCalledTimes(1);
    const [cropArg, rotateArg] = onConfirmCrop.mock.calls[0];
    expect(rotateArg).toBe(0);
    expect(cropArg.x).toBeCloseTo(0.2, 2);
    expect(cropArg.y).toBeCloseTo(0.2, 2);
    expect(cropArg.width).toBeCloseTo(0.5, 2);
    expect(cropArg.height).toBeCloseTo(0.5, 2);
  });

  it('calls onUseFull when Usar foto inteira is clicked', () => {
    const onUseFull = vi.fn();

    render(
      <ImageCropModal
        open={true}
        imageUrl="data:image/png;base64,iVBORw0KGgo="
        imageWidth={800}
        imageHeight={600}
        onCancel={vi.fn()}
        onUseFull={onUseFull}
        onConfirmCrop={vi.fn()}
      />
    );

    fireEvent.click(screen.getByRole('button', { name: /Usar foto inteira/i }));
    expect(onUseFull).toHaveBeenCalledTimes(1);
  });
});
