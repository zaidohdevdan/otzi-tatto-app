import {
  generateStencil,
  reprocessStencil,
  StencilApiError,
  validateImageForUpload,
} from '@/lib/stencilApi';
import { CapturedImage, StencilParams } from '@/lib/types';

const SAMPLE_IMAGE: CapturedImage = {
  uri: 'file:///tmp/art.jpg',
  width: 1200,
  height: 1600,
  fileSize: 1024 * 500,
  mimeType: 'image/jpeg',
};

const SAMPLE_PARAMS: StencilParams = {
  threshold: 5,
  invert: false,
  printerWidthMm: 58,
};

describe('stencilApi', () => {
  const originalFetch = globalThis.fetch;

  afterEach(() => {
    globalThis.fetch = originalFetch;
    jest.restoreAllMocks();
  });

  describe('validateImageForUpload', () => {
    it('accepts images up to 10 MB', () => {
      expect(() =>
        validateImageForUpload({
          ...SAMPLE_IMAGE,
          fileSize: 10 * 1024 * 1024,
        })
      ).not.toThrow();
    });

    it('rejects images larger than 10 MB with a clear message', () => {
      expect(() =>
        validateImageForUpload({
          ...SAMPLE_IMAGE,
          fileSize: 10 * 1024 * 1024 + 1,
        })
      ).toThrow(StencilApiError);
    });
  });

  describe('generateStencil', () => {
    it('uploads multipart image and parses otsu/sauvola headers', async () => {
      const mockBlob = new Blob(['png-bytes'], { type: 'image/png' });
      globalThis.fetch = jest.fn().mockResolvedValue({
        ok: true,
        headers: {
          get: (name: string) => {
            if (name === 'X-Stencil-Job-Id') return 'job-123';
            if (name === 'X-Stencil-Algorithm') return 'sauvola';
            return null;
          },
        },
        blob: async () => mockBlob,
      } as unknown as Response);

      const originalFileReader = globalThis.FileReader;
      class MockFileReader {
        result: string | null = null;
        onloadend: (() => void) | null = null;
        onerror: (() => void) | null = null;
        readAsDataURL() {
          this.result = 'data:image/png;base64,AAAA';
          this.onloadend?.();
        }
      }
      globalThis.FileReader = MockFileReader as unknown as typeof FileReader;

      try {
        const result = await generateStencil(SAMPLE_IMAGE, SAMPLE_PARAMS);
        expect(globalThis.fetch).toHaveBeenCalledTimes(1);
        expect(result.jobId).toBe('job-123');
        expect(result.algorithm).toBe('sauvola');
        expect(result.widthPx).toBe(384);
        expect(result.heightPx).toBe(512);
        expect(result.previewUri).toBe('data:image/png;base64,AAAA');
      } finally {
        globalThis.FileReader = originalFileReader;
      }
    });

    it('throws StencilApiError when server returns non-OK response', async () => {
      globalThis.fetch = jest.fn().mockResolvedValue({
        ok: false,
        text: async () => 'Arquivo inválido',
      } as unknown as Response);

      await expect(
        generateStencil(SAMPLE_IMAGE, SAMPLE_PARAMS)
      ).rejects.toThrow('Arquivo inválido');
    });
  });

  describe('reprocessStencil', () => {
    it('posts JSON parameters to reprocess stages 6-8 without re-uploading', async () => {
      const mockBlob = new Blob(['png-bytes'], { type: 'image/png' });
      globalThis.fetch = jest.fn().mockResolvedValue({
        ok: true,
        blob: async () => mockBlob,
      } as unknown as Response);

      const originalFileReader = globalThis.FileReader;
      class MockFileReader {
        result: string | null = null;
        onloadend: (() => void) | null = null;
        readAsDataURL() {
          this.result = 'data:image/png;base64,BBBB';
          this.onloadend?.();
        }
      }
      globalThis.FileReader = MockFileReader as unknown as typeof FileReader;

      try {
        const result = await reprocessStencil('job-123', SAMPLE_IMAGE, {
          threshold: -10,
          invert: true,
          printerWidthMm: 80,
        });

        expect(globalThis.fetch).toHaveBeenCalledWith(
          expect.stringContaining('/api/v1/stencil/job-123/reprocess'),
          expect.objectContaining({
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              threshold: -10,
              invert: true,
              width_mm: 80,
            }),
          })
        );
        expect(result.widthPx).toBe(576);
        expect(result.previewUri).toBe('data:image/png;base64,BBBB');
      } finally {
        globalThis.FileReader = originalFileReader;
      }
    });
  });
});
