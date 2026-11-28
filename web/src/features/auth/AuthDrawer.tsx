import React, { useEffect, useState } from 'react';
import {
  ArrowLeft,
  CheckCircle2,
  Lock,
  LogOut,
  Mail,
  RefreshCw,
  Trash2,
  User as UserIcon,
} from 'lucide-react';
import clsx from 'clsx';
import { StudioDialog } from '@/components/StudioDialog';
import type { LegalDoc } from '@/features/legal/LegalDrawer';
import { maskEmail } from '@/lib/stencilMetrics';
import { AuthUser, PlanStatus } from '@/lib/types';

export type AuthMode = 'login' | 'register' | 'forgot' | 'reset';

export interface AuthDrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  initialMode?: AuthMode;
  reason?: string | null;
  notice?: string | null;
  resetToken?: string | null;
  loading?: boolean;
  error?: string | null;
  user: AuthUser | null;
  plan: PlanStatus;
  onLogin: (input: { email: string; password: string }) => void;
  onRegister: (input: {
    name: string;
    email: string;
    password: string;
  }) => void;
  onRequestReset?: (email: string) => void;
  onConfirmReset?: (input: { token: string; newPassword: string }) => void;
  onOpenLegal?: (doc: LegalDoc) => void;
  onLogout: () => void;
  onSyncBilling: () => void;
  onDeleteAccount: () => void;
}

export function AuthDrawer({
  open,
  onOpenChange,
  initialMode = 'login',
  reason = null,
  notice = null,
  resetToken = null,
  loading = false,
  error = null,
  user,
  plan,
  onLogin,
  onRegister,
  onRequestReset,
  onConfirmReset,
  onOpenLegal,
  onLogout,
  onSyncBilling,
  onDeleteAccount,
}: AuthDrawerProps) {
  const [mode, setMode] = useState<AuthMode>(initialMode);
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [localError, setLocalError] = useState<string | null>(null);
  const [holdingDelete, setHoldingDelete] = useState(false);

  useEffect(() => {
    if (open) {
      setMode(initialMode);
      setLocalError(null);
      if (initialMode === 'reset') {
        setPassword('');
        setConfirmPassword('');
      }
    }
  }, [open, initialMode]);

  const displayError = localError ?? error;

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    setLocalError(null);

    if (mode === 'reset') {
      if (!resetToken) {
        setLocalError(
          'Link de recuperação ausente ou expirado. Solicite um novo.'
        );
        return;
      }
      if (password.length < 8) {
        setLocalError('A nova senha deve ter pelo menos 8 caracteres.');
        return;
      }
      if (password !== confirmPassword) {
        setLocalError('As duas senhas precisam ser idênticas.');
        return;
      }
      onConfirmReset?.({ token: resetToken, newPassword: password });
      return;
    }

    const trimmedEmail = email.trim();
    if (!trimmedEmail || !trimmedEmail.includes('@')) {
      setLocalError('Informe um e-mail válido.');
      return;
    }

    if (mode === 'forgot') {
      onRequestReset?.(trimmedEmail);
      return;
    }

    if (mode === 'register') {
      if (name.trim().length < 2) {
        setLocalError(
          'Informe seu nome ou nome do estúdio (mín. 2 caracteres).'
        );
        return;
      }
      if (password.length < 8) {
        setLocalError('A senha deve ter pelo menos 8 caracteres.');
        return;
      }
      onRegister({ name: name.trim(), email: trimmedEmail, password });
      return;
    }
    if (!password) {
      setLocalError('Informe sua senha.');
      return;
    }
    onLogin({ email: trimmedEmail, password });
  };

  const title = user
    ? 'MINHA CONTA'
    : mode === 'login'
      ? 'ENTRAR NO ATELIÊ'
      : mode === 'register'
        ? 'CRIAR CONTA'
        : mode === 'forgot'
          ? 'RECUPERAR SENHA'
          : 'DEFINIR NOVA SENHA';

  return (
    <StudioDialog
      open={open}
      onOpenChange={onOpenChange}
      eyebrow="CONTA ÖTZI · SESSÃO PROTEGIDA"
      title={title}
    >
      {user ? (
        <div className="space-y-4">
          <div className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5 sm:p-4">
            <div className="flex items-center justify-between gap-3">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-semibold text-[#faf7f2]">
                  {user.name}
                </p>
                <p className="truncate text-xs text-stone-400">
                  {maskEmail(user.email)}
                </p>
              </div>
              <span className="shrink-0 rounded-full border border-orange-500/45 bg-orange-950/40 px-2.5 py-1 text-[10.5px] font-bold uppercase tracking-wider text-orange-300 sm:px-3 sm:text-[11px]">
                {plan.entitlements.label}
              </span>
            </div>
            <p className="mt-3 text-xs tabular-nums text-stone-400">
              {plan.quotaWindow === 'lifetime' || plan.tier === 'demo' ? (
                <>
                  Créditos gratuitos de IA:{' '}
                  <strong className="text-stone-200">
                    {plan.aiRemainingPeriod ?? plan.aiRemainingToday}
                  </strong>{' '}
                  / {plan.entitlements.monthlyAiQuota ?? 2} (teste único da
                  conta)
                </>
              ) : (
                <>
                  Créditos IA do mês:{' '}
                  <strong className="text-stone-200">
                    {plan.aiRemainingPeriod ?? plan.aiRemainingToday}
                  </strong>{' '}
                  / {plan.entitlements.monthlyAiQuota ?? 60} · hoje:{' '}
                  {plan.aiRemainingToday}/{plan.entitlements.dailyAiQuota}
                </>
              )}
            </p>
          </div>

          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 sm:gap-2.5">
            <button
              type="button"
              disabled={loading}
              onClick={onSyncBilling}
              className="otzi-pressable otzi-hover-surface inline-flex min-h-[44px] items-center justify-center gap-2 whitespace-nowrap rounded-xl border border-white/[0.1] bg-white/[0.04] px-4 text-xs font-semibold text-stone-200"
            >
              <RefreshCw className="h-3.5 w-3.5 shrink-0 text-orange-400" />
              <span>Verificar assinatura</span>
            </button>

            <button
              type="button"
              disabled={loading}
              onClick={onLogout}
              className="otzi-pressable otzi-hover-surface inline-flex min-h-[44px] items-center justify-center gap-2 whitespace-nowrap rounded-xl border border-white/[0.1] bg-white/[0.04] px-4 text-xs font-semibold text-stone-200"
            >
              <LogOut className="h-3.5 w-3.5 shrink-0 text-stone-400" />
              <span>Sair da conta</span>
            </button>
          </div>

          {/* Emil Kowalski's asymmetric hold-to-delete LGPD pattern (2s linear fill, 200ms ease-out release) */}
          <div className="border-t border-white/[0.07] pt-3">
            <button
              type="button"
              onPointerDown={() => setHoldingDelete(true)}
              onPointerUp={() => setHoldingDelete(false)}
              onPointerLeave={() => setHoldingDelete(false)}
              onPointerCancel={() => setHoldingDelete(false)}
              onTransitionEnd={() => {
                if (holdingDelete) {
                  setHoldingDelete(false);
                  onDeleteAccount();
                }
              }}
              className="otzi-pressable relative flex min-h-[44px] w-full items-center justify-center gap-2 overflow-hidden rounded-xl border border-red-500/35 bg-red-950/20 px-4 text-xs font-semibold text-red-200"
            >
              <span
                aria-hidden="true"
                className="pointer-events-none absolute inset-0 bg-red-600/80"
                style={{
                  clipPath: holdingDelete
                    ? 'inset(0 0% 0 0)'
                    : 'inset(0 100% 0 0)',
                  transition: holdingDelete
                    ? 'clip-path 1.8s linear'
                    : 'clip-path 200ms var(--ease-out)',
                }}
              />
              <Trash2 className="relative z-10 h-3.5 w-3.5" />
              <span className="relative z-10">
                {holdingDelete
                  ? 'Continue segurando para excluir…'
                  : 'Segure para excluir conta (LGPD)'}
              </span>
            </button>
          </div>
        </div>
      ) : (
        <form onSubmit={handleSubmit} className="space-y-3.5">
          {reason ? (
            <div className="rounded-xl border border-orange-500/40 bg-orange-950/35 px-3.5 py-2.5 text-xs leading-relaxed text-orange-200">
              {reason}
            </div>
          ) : null}

          {notice ? (
            <div
              role="status"
              className="flex items-start gap-2 rounded-xl border border-emerald-500/40 bg-emerald-950/35 px-3.5 py-2.5 text-xs leading-relaxed text-emerald-200"
            >
              <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
              <span>{notice}</span>
            </div>
          ) : null}

          {mode === 'login' || mode === 'register' ? (
            <div className="grid grid-cols-2 gap-1 rounded-xl border border-white/[0.08] bg-black/40 p-1">
              {(
                [
                  { id: 'login', label: 'Entrar' },
                  { id: 'register', label: 'Criar conta' },
                ] as const
              ).map((tab) => (
                <button
                  key={tab.id}
                  type="button"
                  onClick={() => {
                    setMode(tab.id);
                    setLocalError(null);
                  }}
                  className={clsx(
                    'otzi-pressable rounded-lg py-2 text-xs font-semibold uppercase tracking-wider transition-colors',
                    mode === tab.id
                      ? 'bg-[#ea580c] text-white'
                      : 'text-stone-400'
                  )}
                >
                  {tab.label}
                </button>
              ))}
            </div>
          ) : null}

          {displayError ? (
            <div
              role="alert"
              className="rounded-xl border border-red-600/50 bg-red-950/60 px-3.5 py-2.5 text-xs font-medium text-red-200"
            >
              {displayError}
            </div>
          ) : null}

          {mode === 'forgot' ? (
            <p className="text-xs leading-relaxed text-stone-400">
              Informe o e-mail da sua conta. Enviaremos um link válido por{' '}
              <strong className="text-stone-200">30 minutos</strong> para
              cadastrar uma nova senha.
            </p>
          ) : null}

          {mode === 'reset' ? (
            <p className="text-xs leading-relaxed text-stone-400">
              Escolha uma nova senha forte com pelo menos 8 caracteres. Todas as
              sessões anteriores serão encerradas automaticamente.
            </p>
          ) : null}

          {mode === 'register' ? (
            <label className="block space-y-1.5">
              <span className="text-[11px] font-semibold uppercase tracking-wider text-stone-400">
                Nome ou estúdio
              </span>
              <div className="flex items-center gap-2.5 rounded-xl border border-white/[0.1] bg-[#141317] px-3 sm:px-3.5">
                <UserIcon className="h-4 w-4 shrink-0 text-stone-500" />
                <input
                  type="text"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="Seu nome ou ateliê"
                  autoComplete="name"
                  className="min-w-0 w-full bg-transparent py-2.5 text-base text-[#faf7f2] outline-none placeholder:text-stone-600"
                />
              </div>
            </label>
          ) : null}

          {mode !== 'reset' ? (
            <label className="block space-y-1.5">
              <span className="text-[11px] font-semibold uppercase tracking-wider text-stone-400">
                E-mail
              </span>
              <div className="flex items-center gap-2.5 rounded-xl border border-white/[0.1] bg-[#141317] px-3 sm:px-3.5">
                <Mail className="h-4 w-4 shrink-0 text-stone-500" />
                <input
                  type="email"
                  inputMode="email"
                  autoCapitalize="none"
                  autoCorrect="off"
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder="tatuador@estudio.com"
                  className="min-w-0 w-full bg-transparent py-2.5 text-base text-[#faf7f2] outline-none placeholder:text-stone-600"
                />
              </div>
            </label>
          ) : null}

          {mode !== 'forgot' ? (
            <label className="block space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[11px] font-semibold uppercase tracking-wider text-stone-400">
                  {mode === 'reset'
                    ? 'Nova senha (mín. 8 caracteres)'
                    : `Senha ${mode === 'register' ? '(mín. 8 caracteres)' : ''}`}
                </span>
                {mode === 'login' && onRequestReset ? (
                  <button
                    type="button"
                    onClick={() => {
                      setMode('forgot');
                      setLocalError(null);
                    }}
                    className="text-[11px] font-semibold text-orange-400 underline decoration-orange-500/40 underline-offset-2 hover:text-orange-300"
                  >
                    Esqueci minha senha
                  </button>
                ) : null}
              </div>
              <div className="flex items-center gap-2.5 rounded-xl border border-white/[0.1] bg-[#141317] px-3 sm:px-3.5">
                <Lock className="h-4 w-4 shrink-0 text-stone-500" />
                <input
                  type="password"
                  autoCapitalize="none"
                  autoComplete={
                    mode === 'login' ? 'current-password' : 'new-password'
                  }
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="••••••••"
                  className="min-w-0 w-full bg-transparent py-2.5 text-base text-[#faf7f2] outline-none placeholder:text-stone-600"
                />
              </div>
            </label>
          ) : null}

          {mode === 'reset' ? (
            <label className="block space-y-1.5">
              <span className="text-[11px] font-semibold uppercase tracking-wider text-stone-400">
                Confirmar nova senha
              </span>
              <div className="flex items-center gap-2.5 rounded-xl border border-white/[0.1] bg-[#141317] px-3 sm:px-3.5">
                <Lock className="h-4 w-4 shrink-0 text-stone-500" />
                <input
                  type="password"
                  autoCapitalize="none"
                  autoComplete="new-password"
                  value={confirmPassword}
                  onChange={(e) => setConfirmPassword(e.target.value)}
                  placeholder="••••••••"
                  className="min-w-0 w-full bg-transparent py-2.5 text-base text-[#faf7f2] outline-none placeholder:text-stone-600"
                />
              </div>
            </label>
          ) : null}

          <button
            type="submit"
            disabled={loading}
            className="otzi-pressable otzi-hover-lift mt-2 inline-flex min-h-[48px] w-full items-center justify-center rounded-2xl bg-[#ea580c] px-5 py-3 text-sm font-semibold text-white shadow-[0_8px_22px_-8px_rgba(234,88,12,0.75)] disabled:opacity-60"
          >
            {loading
              ? 'Processando…'
              : mode === 'login'
                ? 'Entrar na conta'
                : mode === 'register'
                  ? 'Criar conta gratuita'
                  : mode === 'forgot'
                    ? 'Enviar link de recuperação'
                    : 'Salvar nova senha'}
          </button>

          {mode === 'forgot' || mode === 'reset' ? (
            <button
              type="button"
              disabled={loading}
              onClick={() => {
                setMode('login');
                setLocalError(null);
              }}
              className="otzi-pressable otzi-hover-surface inline-flex min-h-[40px] w-full items-center justify-center gap-1.5 rounded-xl border border-white/[0.08] bg-white/[0.03] px-4 text-xs font-semibold text-stone-300"
            >
              <ArrowLeft className="h-3.5 w-3.5" />
              <span>Voltar para o login</span>
            </button>
          ) : null}

          {mode === 'register' && onOpenLegal ? (
            <p className="text-center text-[11px] leading-relaxed text-stone-500">
              Ao criar sua conta, você concorda com os{' '}
              <button
                type="button"
                onClick={() => onOpenLegal('terms')}
                className="font-medium text-stone-300 underline decoration-stone-600 underline-offset-2 hover:text-white"
              >
                Termos de Uso
              </button>{' '}
              e a{' '}
              <button
                type="button"
                onClick={() => onOpenLegal('privacy')}
                className="font-medium text-stone-300 underline decoration-stone-600 underline-offset-2 hover:text-white"
              >
                Política de Privacidade (LGPD)
              </button>
              .
            </p>
          ) : (
            <p className="text-center text-[11px] text-stone-500">
              Sessão protegida via cookie HttpOnly e criptografia PBKDF2-600k.
            </p>
          )}
        </form>
      )}
    </StudioDialog>
  );
}
