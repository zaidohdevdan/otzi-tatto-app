import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  confirmPasswordReset,
  createBillingCheckout,
  extractTattooWithAI,
  fetchMe,
  generateStencil,
  hasSessionCookie,
  loginAccount,
  logoutAccount,
  removeBackgroundWithAI,
  requestPasswordReset,
  subscribePlan,
  validateImageForUpload,
} from '@/lib/stencilApi';
import { CapturedImage, StencilParams } from '@/lib/types';

const SAMPLE_FILE = new File(['hello'], 'tattoo.png', { type: 'image/png' });
const SAMPLE_IMAGE: CapturedImage = {
  file: SAMPLE_FILE,
  previewUrl: 'blob:http://127.0.0.1/orig',
  width: 800,
  height: 1000,
  fileSize: 512000,
  mimeType: 'image/png',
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

describe('web stencilApi (HttpOnly cookies + CSRF)', () => {
  const originalFetch = globalThis.fetch;

  afterEach(() => {
    globalThis.fetch = originalFetch;
    document.cookie = 'otzi_csrf=; Max-Age=-1; Path=/';
    localStorage.clear();
    sessionStorage.clear();
    vi.restoreAllMocks();
  });

  it('validates allowed image mime types and 10 MB size cap', () => {
    expect(() =>
      validateImageForUpload(10 * 1024 * 1024, 'image/png')
    ).not.toThrow();
    expect(() =>
      validateImageForUpload(10 * 1024 * 1024 + 1, 'image/png')
    ).toThrow(/10 MB/);
    expect(() => validateImageForUpload(1024, 'application/pdf')).toThrow(
      /Formato não suportado/
    );
  });

  it('sends credentials=include and attaches X-CSRF-Token without touching localStorage', async () => {
    document.cookie = 'otzi_csrf=csrf_abc123; Path=/';

    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({
          user: { id: 'usr_1', name: 'Ana Ink', email: 'ana@otzi.test' },
          plan: { tier: 'plus', ai_used_today: 0, ai_remaining_today: 100 },
        }),
      } as unknown as Response)
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({
          user: { id: 'usr_1', name: 'Ana Ink', email: 'ana@otzi.test' },
          plan: { tier: 'plus', ai_used_today: 0, ai_remaining_today: 100 },
        }),
      } as unknown as Response)
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({
          tier: 'pro',
          ai_used_today: 0,
          ai_remaining_today: 500,
        }),
      } as unknown as Response)
      .mockResolvedValueOnce({
        ok: true,
      } as unknown as Response);

    globalThis.fetch = fetchMock;

    const logged = await loginAccount({
      email: 'ana@otzi.test',
      password: 'password123',
    });
    expect(logged.user.email).toBe('ana@otzi.test');
    expect(localStorage.length).toBe(0);
    expect(sessionStorage.length).toBe(0);

    const me = await fetchMe();
    expect(me?.plan.tier).toBe('plus');
    expect(fetchMock.mock.calls[1][1]).toEqual(
      expect.objectContaining({ credentials: 'include' })
    );

    const sub = await subscribePlan('pro');
    expect(sub.tier).toBe('pro');
    expect(fetchMock.mock.calls[2][1]).toEqual(
      expect.objectContaining({
        credentials: 'include',
        headers: expect.objectContaining({
          'X-CSRF-Token': 'csrf_abc123',
        }),
      })
    );

    await logoutAccount();
    expect(fetchMock.mock.calls[3][1]).toEqual(
      expect.objectContaining({
        method: 'POST',
        credentials: 'include',
        headers: expect.objectContaining({
          'X-CSRF-Token': 'csrf_abc123',
        }),
      })
    );
  });

  it('parses ObjectURL preview and studio headers on generateStencil and extractTattooWithAI', async () => {
    document.cookie = 'otzi_csrf=csrf_999; Path=/';
    const pngBlob = new Blob(['png-bytes'], { type: 'image/png' });

    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        headers: new Headers({
          'X-Stencil-Job-Id': 'job-web-1',
          'X-Stencil-Algorithm': 'original',
          'X-Stencil-Width-Px': '576',
          'X-Stencil-Height-Px': '720',
          'X-Stencil-Ink-Pct': '14.5',
          'X-Stencil-Tier': 'plus',
          'X-Stencil-Locked': 'false',
        }),
        blob: async () => pngBlob,
      } as unknown as Response)
      .mockResolvedValueOnce({
        ok: true,
        headers: new Headers({
          'X-Stencil-Job-Id': 'job-web-ai',
          'X-Stencil-Algorithm': 'studio_line',
          'X-Stencil-AI-Extracted': 'true',
          'X-Stencil-AI-Provider': 'gemini',
          'X-Stencil-HD': 'true',
        }),
        blob: async () => pngBlob,
      } as unknown as Response)
      .mockResolvedValueOnce({
        ok: true,
        headers: new Headers({
          'X-Stencil-Job-Id': 'job-web-bg',
          'X-Stencil-Algorithm': 'shading_map',
          'X-Stencil-AI-Extracted': 'true',
          'X-Stencil-BG-Removed': 'true',
          'X-Stencil-AI-Provider': 'gemini_vision',
          'X-Stencil-AI-Fallback': 'true',
        }),
        blob: async () => pngBlob,
      } as unknown as Response);

    globalThis.fetch = fetchMock;

    const gen = await generateStencil(SAMPLE_IMAGE, PARAMS);
    expect(gen.jobId).toBe('job-web-1');
    expect(gen.algorithm).toBe('original');
    expect(gen.widthPx).toBe(576);
    expect(gen.heightPx).toBe(720);
    expect(gen.inkCoveragePct).toBe(14.5);
    expect(gen.aiFallback).toBeUndefined();

    const ai = await extractTattooWithAI('job-web-1', SAMPLE_IMAGE, PARAMS);
    expect(ai.aiExtracted).toBe(true);
    expect(ai.hdExtracted).toBe(true);
    expect(ai.aiProvider).toBe('gemini');
    expect(ai.aiFallback).toBeUndefined();
    expect(fetchMock.mock.calls[1][1]).toEqual(
      expect.objectContaining({
        credentials: 'include',
        headers: expect.objectContaining({ 'X-CSRF-Token': 'csrf_999' }),
      })
    );

    const bg = await removeBackgroundWithAI('job-web-1', SAMPLE_IMAGE, PARAMS);
    expect(bg.jobId).toBe('job-web-bg');
    expect(bg.algorithm).toBe('shading_map');
    expect(bg.bgRemoved).toBe(true);
    expect(bg.aiProvider).toBe('gemini_vision');
    expect(bg.aiFallback).toBe(true);
    expect(fetchMock.mock.calls[2][0]).toContain(
      '/api/v1/stencil/job-web-1/remove-bg'
    );
  });

  it('skips speculative /me network request and returns null when no session cookie is present', async () => {
    document.cookie =
      'otzi_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT; Path=/';
    expect(hasSessionCookie()).toBe(false);

    const fetchMock = vi.fn();
    globalThis.fetch = fetchMock;

    const me = await fetchMe();
    expect(me).toBeNull();
    expect(fetchMock).not.toHaveBeenCalled();

    // Forced check still queries backend when explicitly requested
    fetchMock.mockResolvedValueOnce({
      status: 401,
      ok: false,
    } as unknown as Response);
    const forced = await fetchMe({ force: true });
    expect(forced).toBeNull();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('creates Mercado Pago Checkout Pro session with credentials and CSRF header', async () => {
    document.cookie = 'otzi_csrf=csrf_mp_888; Path=/';

    const fetchMock = vi.fn().mockResolvedValueOnce({
      ok: true,
      json: async () => ({
        provider: 'mercadopago',
        checkout_url:
          'https://www.mercadopago.com.br/checkout/v1/redirect?pref_id=pref_1',
        preference_id: 'pref_1',
        tier: 'pro',
        amount_brl: 59.9,
        sandbox: false,
      }),
    } as unknown as Response);
    globalThis.fetch = fetchMock;

    const sess = await createBillingCheckout('pro');
    expect(sess.provider).toBe('mercadopago');
    expect(sess.tier).toBe('pro');
    expect(sess.checkoutUrl).toContain('mercadopago.com.br');
    expect(fetchMock.mock.calls[0][1]).toEqual(
      expect.objectContaining({
        method: 'POST',
        credentials: 'include',
        headers: expect.objectContaining({
          'X-CSRF-Token': 'csrf_mp_888',
        }),
      })
    );
  });

  it('requests password reset and confirms new password against auth endpoints', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({
          ok: true,
          message: 'Se existir uma conta com este e-mail, enviaremos um link.',
        }),
      } as unknown as Response)
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({
          ok: true,
          message: 'Senha redefinida com sucesso.',
        }),
      } as unknown as Response);
    globalThis.fetch = fetchMock;

    const forgotMsg = await requestPasswordReset('artista@otzi.test');
    expect(forgotMsg).toContain('enviaremos um link');
    expect(fetchMock.mock.calls[0][0]).toContain(
      '/api/v1/auth/forgot-password'
    );

    const resetMsg = await confirmPasswordReset(
      'tok_abc_123456',
      'novaSenha123'
    );
    expect(resetMsg).toContain('redefinida com sucesso');
    expect(fetchMock.mock.calls[1][0]).toContain('/api/v1/auth/reset-password');
  });
});
