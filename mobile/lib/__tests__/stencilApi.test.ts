import {
  deleteAccount,
  extractTattooWithAI,
  fetchMe,
  fetchPlan,
  generateStencil,
  loginAccount,
  logoutAccount,
  registerAccount,
  reprocessStencil,
  setAuthToken,
  StencilApiError,
  subscribePlan,
  syncBilling,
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
    setAuthToken(null);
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
    it('uploads multipart image and parses studio_line and SaaS headers', async () => {
      const mockBlob = new Blob(['png-bytes'], { type: 'image/png' });
      globalThis.fetch = jest.fn().mockResolvedValue({
        ok: true,
        headers: {
          get: (name: string) => {
            if (name === 'X-Stencil-Job-Id') return 'job-123';
            if (name === 'X-Stencil-Algorithm') return 'studio_line';
            if (name === 'X-Stencil-Tier') return 'demo';
            if (name === 'X-Stencil-Locked') return 'true';
            if (name === 'X-Stencil-HD') return 'true';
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
        expect(result.algorithm).toBe('studio_line');
        expect(result.tier).toBe('demo');
        expect(result.locked).toBe(true);
        expect(result.hdExtracted).toBe(true);
        expect(result.widthPx).toBe(384);
        expect(result.heightPx).toBe(512);
        expect(result.previewUri).toBe('data:image/png;base64,AAAA');
      } finally {
        globalThis.FileReader = originalFileReader;
      }
    });

    it('sends mirror field and parses X-Stencil-Source', async () => {
      const mockBlob = new Blob(['png-bytes'], { type: 'image/png' });
      const fetchMock = jest.fn().mockResolvedValue({
        ok: true,
        headers: {
          get: (name: string) => {
            if (name === 'X-Stencil-Job-Id') return 'job-photo';
            if (name === 'X-Stencil-Algorithm') return 'studio_line';
            if (name === 'X-Stencil-Source') return 'photo';
            return null;
          },
        },
        blob: async () => mockBlob,
      } as unknown as Response);
      globalThis.fetch = fetchMock;

      const originalFileReader = globalThis.FileReader;
      class MockFileReader {
        result: string | null = null;
        onloadend: (() => void) | null = null;
        readAsDataURL() {
          this.result = 'data:image/png;base64,CCCC';
          this.onloadend?.();
        }
      }
      globalThis.FileReader = MockFileReader as unknown as typeof FileReader;

      try {
        const result = await generateStencil(SAMPLE_IMAGE, {
          ...SAMPLE_PARAMS,
          mirror: true,
        });
        const [, reqInit] = fetchMock.mock.calls[0] as [
          string,
          { body: FormData },
        ];
        expect(reqInit.body.get('mirror')).toBe('true');
        expect(result.sourceKind).toBe('photo');
        expect(result.algorithm).toBe('studio_line');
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
            headers: expect.objectContaining({
              'Content-Type': 'application/json',
              'X-Otzi-Client-Id': expect.any(String),
            }),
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

    it('forwards mirror and studio modes in reprocessStencil JSON payload', async () => {
      const mockBlob = new Blob(['png-bytes'], { type: 'image/png' });
      globalThis.fetch = jest.fn().mockResolvedValue({
        ok: true,
        headers: {
          get: (name: string) => {
            if (name === 'X-Stencil-Source') return 'photo';
            if (name === 'X-Stencil-Algorithm') return 'color_realism';
            return null;
          },
        },
        blob: async () => mockBlob,
      } as unknown as Response);

      const originalFileReader = globalThis.FileReader;
      class MockFileReader {
        result: string | null = null;
        onloadend: (() => void) | null = null;
        readAsDataURL() {
          this.result = 'data:image/png;base64,DDDD';
          this.onloadend?.();
        }
      }
      globalThis.FileReader = MockFileReader as unknown as typeof FileReader;

      try {
        const result = await reprocessStencil('job-123', SAMPLE_IMAGE, {
          threshold: 0,
          invert: false,
          printerWidthMm: 80,
          mode: 'color_realism',
          mirror: true,
        });

        expect(globalThis.fetch).toHaveBeenCalledWith(
          expect.stringContaining('/api/v1/stencil/job-123/reprocess'),
          expect.objectContaining({
            body: JSON.stringify({
              threshold: 0,
              invert: false,
              width_mm: 80,
              mode: 'color_realism',
              mirror: true,
            }),
          })
        );
        expect(result.sourceKind).toBe('photo');
        expect(result.algorithm).toBe('color_realism');
      } finally {
        globalThis.FileReader = originalFileReader;
      }
    });

    it('sends all 6 studio modes and parses matching algorithm header', async () => {
      const studioModes = [
        'bw_realism',
        'color_realism',
        'stipple',
        'studio_line',
        'blackwork',
        'dotwork',
      ] as const;

      const originalFileReader = globalThis.FileReader;
      class MockFileReader {
        result: string | null = null;
        onloadend: (() => void) | null = null;
        readAsDataURL() {
          this.result = 'data:image/png;base64,EEEE';
          this.onloadend?.();
        }
      }
      globalThis.FileReader = MockFileReader as unknown as typeof FileReader;

      try {
        for (const mode of studioModes) {
          const mockBlob = new Blob(['png-bytes'], { type: 'image/png' });
          const fetchMock = jest.fn().mockResolvedValue({
            ok: true,
            headers: {
              get: (name: string) => {
                if (name === 'X-Stencil-Job-Id') return `job-${mode}`;
                if (name === 'X-Stencil-Algorithm') return mode;
                return null;
              },
            },
            blob: async () => mockBlob,
          } as unknown as Response);
          globalThis.fetch = fetchMock;

          const result = await generateStencil(SAMPLE_IMAGE, {
            ...SAMPLE_PARAMS,
            mode,
          });
          const [, reqInit] = fetchMock.mock.calls[0] as [
            string,
            { body: FormData },
          ];
          expect(reqInit.body.get('mode')).toBe(mode);
          expect(result.algorithm).toBe(mode);
        }
      } finally {
        globalThis.FileReader = originalFileReader;
      }
    });

    it('serializes erase_strokes in generateStencil FormData and reprocessStencil JSON only when non-empty', async () => {
      const mockBlob = new Blob(['png-bytes'], { type: 'image/png' });
      const fetchMock = jest.fn().mockResolvedValue({
        ok: true,
        headers: { get: () => null },
        blob: async () => mockBlob,
      } as unknown as Response);
      globalThis.fetch = fetchMock;

      const originalFileReader = globalThis.FileReader;
      class MockFileReader {
        result: string | null = null;
        onloadend: (() => void) | null = null;
        readAsDataURL() {
          this.result = 'data:image/png;base64,IIII';
          this.onloadend?.();
        }
      }
      globalThis.FileReader = MockFileReader as unknown as typeof FileReader;

      const strokes = [
        {
          radius: 0.03125,
          points: [
            { x: 0.2, y: 0.3 },
            { x: 0.5, y: 0.6 },
          ],
        },
      ];

      try {
        await generateStencil(SAMPLE_IMAGE, {
          ...SAMPLE_PARAMS,
          eraseStrokes: strokes,
        });
        const [, createInit] = fetchMock.mock.calls[0] as [
          string,
          { body: FormData },
        ];
        expect(createInit.body.get('erase_strokes')).toBe(
          JSON.stringify(strokes)
        );

        await reprocessStencil('job-erase', SAMPLE_IMAGE, {
          ...SAMPLE_PARAMS,
          eraseStrokes: strokes,
        });
        expect(fetchMock.mock.calls[1][1]).toEqual(
          expect.objectContaining({
            body: JSON.stringify({
              threshold: 5,
              invert: false,
              width_mm: 58,
              erase_strokes: strokes,
            }),
          })
        );

        await reprocessStencil('job-erase', SAMPLE_IMAGE, {
          ...SAMPLE_PARAMS,
          eraseStrokes: [],
        });
        expect(fetchMock.mock.calls[2][1]).toEqual(
          expect.objectContaining({
            body: JSON.stringify({
              threshold: 5,
              invert: false,
              width_mm: 58,
            }),
          })
        );
      } finally {
        globalThis.FileReader = originalFileReader;
      }
    });
  });

  describe('extractTattooWithAI', () => {
    it('posts to extract-ai and parses X-Stencil-AI-Extracted and X-Stencil-AI-Provider headers', async () => {
      const mockBlob = new Blob(['png-bytes'], { type: 'image/png' });
      const fetchMock = jest.fn().mockResolvedValue({
        ok: true,
        headers: {
          get: (name: string) => {
            if (name === 'X-Stencil-Job-Id') return 'job-ai-99';
            if (name === 'X-Stencil-Algorithm') return 'bw_realism';
            if (name === 'X-Stencil-Source') return 'flash';
            if (name === 'X-Stencil-AI-Extracted') return 'true';
            if (name === 'X-Stencil-AI-Provider') return 'openai';
            return null;
          },
        },
        blob: async () => mockBlob,
      } as unknown as Response);
      globalThis.fetch = fetchMock;

      const originalFileReader = globalThis.FileReader;
      class MockFileReader {
        result: string | null = null;
        onloadend: (() => void) | null = null;
        readAsDataURL() {
          this.result = 'data:image/png;base64,JJJJ';
          this.onloadend?.();
        }
      }
      globalThis.FileReader = MockFileReader as unknown as typeof FileReader;

      try {
        const result = await extractTattooWithAI('job-orig-1', SAMPLE_IMAGE, {
          threshold: 0,
          invert: false,
          printerWidthMm: 80,
          mode: 'color_realism',
        });

        expect(fetchMock).toHaveBeenCalledWith(
          expect.stringContaining('/api/v1/stencil/job-orig-1/extract-ai'),
          expect.objectContaining({
            method: 'POST',
            headers: expect.objectContaining({
              'Content-Type': 'application/json',
              'X-Otzi-Client-Id': expect.any(String),
            }),
          })
        );
        expect(result.jobId).toBe('job-ai-99');
        expect(result.aiExtracted).toBe(true);
        expect(result.aiProvider).toBe('openai');
      } finally {
        globalThis.FileReader = originalFileReader;
      }
    });

    it('surfaces clean StencilApiError when server returns non-OK on extract-ai', async () => {
      globalThis.fetch = jest.fn().mockResolvedValue({
        ok: false,
        text: async () => 'Extração com IA não configurada no servidor.',
      } as unknown as Response);

      await expect(
        extractTattooWithAI('job-orig-1', SAMPLE_IMAGE, SAMPLE_PARAMS)
      ).rejects.toThrow('Extração com IA não configurada no servidor.');
    });
  });

  describe('SaaS plan endpoints', () => {
    it('fetches current plan and subscribes to plus/pro tiers', async () => {
      globalThis.fetch = jest
        .fn()
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({
            tier: 'demo',
            ai_used_today: 1,
            ai_remaining_today: 2,
          }),
        } as unknown as Response)
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({
            tier: 'pro',
            ai_used_today: 1,
            ai_remaining_today: 499,
          }),
        } as unknown as Response);

      const current = await fetchPlan();
      expect(current.tier).toBe('demo');
      expect(current.aiRemainingToday).toBe(2);

      const upgraded = await subscribePlan('pro');
      expect(upgraded.tier).toBe('pro');
      expect(upgraded.entitlements.allowHdExtract).toBe(true);
    });

    it('rejects subscribePlan with StencilApiError on 401 unauthorized', async () => {
      globalThis.fetch = jest.fn().mockResolvedValue({
        ok: false,
        status: 401,
        text: async () => 'Faça login ou crie uma conta para assinar um plano.',
      } as unknown as Response);

      await expect(subscribePlan('plus')).rejects.toThrow(
        'Faça login ou crie uma conta para assinar um plano.'
      );
    });

    it('syncs billing state and parses subscription metadata', async () => {
      setAuthToken('jwt.sync.token');
      globalThis.fetch = jest.fn().mockResolvedValue({
        ok: true,
        json: async () => ({
          tier: 'pro',
          ai_used_today: 2,
          ai_remaining_today: 498,
          billing_mode: 'revenuecat',
          subscription_status: 'active',
          provider: 'revenuecat',
          expires_at: '2026-12-26T12:00:00Z',
        }),
      } as unknown as Response);

      const synced = await syncBilling();
      expect(synced.tier).toBe('pro');
      expect(synced.billingMode).toBe('revenuecat');
      expect(synced.subscriptionStatus).toBe('active');
      expect(synced.provider).toBe('revenuecat');
      expect(synced.expiresAt).toBe('2026-12-26T12:00:00Z');
    });
  });

  describe('auth endpoints', () => {
    it('registers, logs in, and attaches Authorization Bearer header on fetchMe', async () => {
      const fetchMock = jest
        .fn()
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({
            token: 'jwt.reg.token',
            user: { id: 'usr_1', name: 'Ana', email: 'ana@ink.com' },
            plan: { tier: 'demo', ai_used_today: 0, ai_remaining_today: 3 },
          }),
        } as unknown as Response)
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({
            token: 'jwt.login.token',
            user: { id: 'usr_1', name: 'Ana', email: 'ana@ink.com' },
            plan: { tier: 'plus', ai_used_today: 1, ai_remaining_today: 99 },
          }),
        } as unknown as Response)
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({
            user: { id: 'usr_1', name: 'Ana', email: 'ana@ink.com' },
            plan: { tier: 'plus', ai_used_today: 1, ai_remaining_today: 99 },
          }),
        } as unknown as Response);
      globalThis.fetch = fetchMock;

      const reg = await registerAccount({
        name: 'Ana',
        email: 'ana@ink.com',
        password: 'password123',
      });
      expect(reg.token).toBe('jwt.reg.token');
      expect(reg.user.email).toBe('ana@ink.com');

      const login = await loginAccount({
        email: 'ana@ink.com',
        password: 'password123',
      });
      expect(login.token).toBe('jwt.login.token');
      expect(login.plan.tier).toBe('plus');

      setAuthToken(login.token);
      const me = await fetchMe();
      expect(me.user.id).toBe('usr_1');
      expect(fetchMock.mock.calls[2][1]).toEqual(
        expect.objectContaining({
          headers: expect.objectContaining({
            Authorization: 'Bearer jwt.login.token',
          }),
        })
      );
    });

    it('calls server logout and delete account endpoints with Bearer token', async () => {
      setAuthToken('jwt.sec.token');
      const fetchMock = jest
        .fn()
        .mockResolvedValueOnce({ ok: true } as unknown as Response)
        .mockResolvedValueOnce({ ok: true } as unknown as Response);
      globalThis.fetch = fetchMock;

      await logoutAccount();
      await deleteAccount();

      expect(fetchMock).toHaveBeenNthCalledWith(
        1,
        expect.stringContaining('/api/v1/auth/logout'),
        expect.objectContaining({ method: 'POST' })
      );
      expect(fetchMock).toHaveBeenNthCalledWith(
        2,
        expect.stringContaining('/api/v1/auth/me'),
        expect.objectContaining({ method: 'DELETE' })
      );
    });
  });
});
