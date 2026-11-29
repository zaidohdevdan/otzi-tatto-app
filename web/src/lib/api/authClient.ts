import { AuthUser, PlanStatus } from '../types';
import {
  API_BASE,
  StencilApiError,
  buildHeaders,
  hasSessionCookie,
} from './httpClient';
import { parsePlanStatusPayload } from './planCatalog';

function parseAuthUserPayload(raw: unknown): AuthUser {
  const data = (raw ?? {}) as Record<string, unknown>;
  return {
    id: typeof data.id === 'string' ? data.id : '',
    name: typeof data.name === 'string' ? data.name : '',
    email: typeof data.email === 'string' ? data.email : '',
    createdAt:
      typeof data.created_at === 'string' ? data.created_at : undefined,
  };
}

export async function registerAccount(input: {
  name: string;
  email: string;
  password: string;
}): Promise<{ user: AuthUser; plan: PlanStatus }> {
  const response = await fetch(`${API_BASE}/api/v1/auth/register`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
    body: JSON.stringify(input),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível concluir o cadastro.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  return {
    user: parseAuthUserPayload(raw.user),
    plan: parsePlanStatusPayload(raw.plan),
  };
}

export async function loginAccount(input: {
  email: string;
  password: string;
}): Promise<{ user: AuthUser; plan: PlanStatus }> {
  const response = await fetch(`${API_BASE}/api/v1/auth/login`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
    body: JSON.stringify(input),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'E-mail ou senha incorretos.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  return {
    user: parseAuthUserPayload(raw.user),
    plan: parsePlanStatusPayload(raw.plan),
  };
}

export async function fetchMe(options?: { force?: boolean }): Promise<{
  user: AuthUser;
  plan: PlanStatus;
} | null> {
  if (!options?.force && !hasSessionCookie()) {
    return null;
  }
  const response = await fetch(`${API_BASE}/api/v1/auth/me`, {
    method: 'GET',
    credentials: 'include',
    headers: buildHeaders(),
  });
  if (response.status === 401) {
    return null;
  }
  if (!response.ok) {
    throw new StencilApiError(
      'Não foi possível validar sua sessão.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  return {
    user: parseAuthUserPayload(raw.user),
    plan: parsePlanStatusPayload(raw.plan),
  };
}

export async function logoutAccount(): Promise<void> {
  await fetch(`${API_BASE}/api/v1/auth/logout`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders(undefined, true),
  }).catch(() => undefined);
}

export async function requestPasswordReset(email: string): Promise<string> {
  const response = await fetch(`${API_BASE}/api/v1/auth/forgot-password`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
    body: JSON.stringify({ email }),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível solicitar a recuperação de senha.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  return typeof raw.message === 'string' && raw.message
    ? raw.message
    : 'Se existir uma conta com este e-mail, enviaremos um link de recuperação válido por 30 minutos.';
}

export async function confirmPasswordReset(
  token: string,
  newPassword: string
): Promise<string> {
  const response = await fetch(`${API_BASE}/api/v1/auth/reset-password`, {
    method: 'POST',
    credentials: 'include',
    headers: buildHeaders({ 'Content-Type': 'application/json' }),
    body: JSON.stringify({ token, new_password: newPassword }),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Link de recuperação inválido ou expirado.',
      response.status
    );
  }
  const raw = (await response.json()) as Record<string, unknown>;
  return typeof raw.message === 'string' && raw.message
    ? raw.message
    : 'Senha redefinida com sucesso. Faça login com sua nova senha.';
}

export async function deleteAccount(): Promise<void> {
  const response = await fetch(`${API_BASE}/api/v1/auth/me`, {
    method: 'DELETE',
    credentials: 'include',
    headers: buildHeaders(undefined, true),
  });
  if (!response.ok) {
    const msg = (await response.text().catch(() => '')).trim();
    throw new StencilApiError(
      msg || 'Não foi possível excluir a conta.',
      response.status
    );
  }
}
