export const MAX_UPLOAD_BYTES = 10 * 1024 * 1024;
export const REQUEST_TIMEOUT_MS = 30_000;
export const AI_EXTRACT_TIMEOUT_MS = 75_000;
export const API_BASE = (import.meta.env.VITE_API_URL ?? '').replace(/\/$/, '');

let anonClientId = '';

export function getClientId(): string {
  if (!anonClientId) {
    const rand =
      typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
        ? crypto.randomUUID().replace(/-/g, '').slice(0, 12)
        : Math.random().toString(36).slice(2, 14);
    anonClientId = `web_${rand}`;
  }
  return anonClientId;
}

export function readCsrfToken(): string | null {
  if (typeof document === 'undefined') return null;
  const cookies = document.cookie ? document.cookie.split('; ') : [];
  for (const entry of cookies) {
    const eq = entry.indexOf('=');
    if (eq <= 0) continue;
    const name = entry.slice(0, eq).trim();
    if (name === 'otzi_csrf') {
      return decodeURIComponent(entry.slice(eq + 1));
    }
  }
  return null;
}

export function hasSessionCookie(): boolean {
  return readCsrfToken() !== null;
}

export function buildHeaders(
  extra?: Record<string, string>,
  includeCsrf = false
): Record<string, string> {
  const csrf = includeCsrf ? readCsrfToken() : null;
  return {
    ...extra,
    'X-Otzi-Client-Id': getClientId(),
    ...(csrf ? { 'X-CSRF-Token': csrf } : {}),
  };
}

export class StencilApiError extends Error {
  status?: number;

  constructor(message: string, status?: number) {
    super(message);
    this.name = 'StencilApiError';
    this.status = status;
  }
}
