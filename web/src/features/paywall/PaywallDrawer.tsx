import { Check, Crown, Lock, RefreshCw, Sparkles } from 'lucide-react';
import clsx from 'clsx';
import { StudioDialog } from '@/components/StudioDialog';
import type { LegalDoc } from '@/features/legal/LegalDrawer';
import { AuthUser, PlanStatus, PlanTier } from '@/lib/types';

export interface PaywallDrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  plan: PlanStatus;
  user: AuthUser | null;
  reason?: string | null;
  loading?: boolean;
  restoring?: boolean;
  onSelectTier: (tier: PlanTier) => void;
  onSyncBilling: () => void;
  onOpenAuth: () => void;
  onOpenLegal?: (doc: LegalDoc) => void;
  onTrySample?: () => void;
}

const PLAN_FEATURES: Record<PlanTier, string[]> = {
  demo: [
    "Prévia ao vivo nos 6 estilos (com marca d'água)",
    'Antes/Depois, Carbono Roxo, Borracha e medidas em cm',
    '2 créditos gratuitos de IA (extrair da pele ou remover fundo)',
  ],
  plus: [
    "Remove a marca d'água e libera Download & Compartilhar PNG",
    'Estúdio ilimitado nos 6 estilos em alta nitidez',
    '60 créditos de IA/mês (máx. 8/dia) para extrair arte e remover fundo',
  ],
  pro: [
    'Tudo do plano Plus liberado',
    'Extração & Remoção de Fundo IA HD Pro (reconstrução 3×)',
    '180 créditos de IA/mês (máx. 20/dia) com prioridade máxima',
  ],
};

export function PaywallDrawer({
  open,
  onOpenChange,
  plan,
  user,
  reason = null,
  loading = false,
  restoring = false,
  onSelectTier,
  onSyncBilling,
  onOpenAuth,
  onOpenLegal,
  onTrySample,
}: PaywallDrawerProps) {
  return (
    <StudioDialog
      open={open}
      onOpenChange={onOpenChange}
      eyebrow="ÖTZI TATTOO SAAS"
      title="ESCOLHA SEU PLANO"
    >
      <div className="space-y-3.5">
        {reason ? (
          <div className="rounded-xl border border-orange-500/45 bg-orange-950/35 px-3.5 py-2.5 text-xs font-medium text-orange-200">
            {reason}
          </div>
        ) : null}

        {!user ? (
          <div className="flex flex-wrap items-center justify-between gap-2.5 rounded-2xl border border-white/[0.08] bg-white/[0.03] px-3 py-2.5 min-[360px]:flex-nowrap sm:px-3.5">
            <span className="min-w-0 flex-1 text-xs leading-snug text-stone-300">
              Entre para vincular seu plano ou Pix ao seu estúdio.
            </span>
            <button
              type="button"
              onClick={onOpenAuth}
              className="otzi-pressable shrink-0 rounded-xl border border-orange-500/50 bg-orange-950/40 px-3 py-1.5 text-xs font-semibold text-orange-200"
            >
              Entrar
            </button>
          </div>
        ) : null}

        {plan.plans.map((item) => {
          const active = plan.tier === item.tier;
          const isPro = item.tier === 'pro';
          const features = PLAN_FEATURES[item.tier];

          return (
            <div
              key={item.tier}
              className={clsx(
                'rounded-2xl border p-3.5 transition-colors sm:p-4',
                isPro
                  ? 'border-orange-500/65 bg-[#16100d]'
                  : active
                    ? 'border-stone-500/75 bg-[#141317]'
                    : 'border-white/[0.08] bg-white/[0.02]'
              )}
            >
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <div className="flex items-center gap-2">
                  {item.tier === 'pro' ? (
                    <Crown className="h-4 w-4 shrink-0 text-orange-400" />
                  ) : item.tier === 'plus' ? (
                    <Sparkles className="h-4 w-4 shrink-0 text-orange-400" />
                  ) : (
                    <Lock className="h-4 w-4 shrink-0 text-stone-400" />
                  )}
                  <span className="font-display text-2xl tracking-wider text-[#faf7f2]">
                    {item.label}
                  </span>
                </div>

                <div className="flex flex-wrap items-center gap-1.5 sm:gap-2">
                  {isPro ? (
                    <span className="rounded-md border border-orange-500/50 bg-orange-600/20 px-1.5 py-0.5 text-[9.5px] font-bold uppercase tracking-wider text-orange-300 sm:px-2 sm:text-[10px]">
                      RECOMENDADO
                    </span>
                  ) : null}
                  <span className="shrink-0 text-sm font-bold text-[#faf7f2] tabular-nums">
                    {item.priceMonthlyBrl}
                  </span>
                </div>
              </div>

              <ul className="mt-3 space-y-1.5">
                {features.map((feat) => (
                  <li
                    key={feat}
                    className="flex items-start gap-2 text-xs text-stone-300"
                  >
                    <Check className="mt-0.5 h-3.5 w-3.5 shrink-0 text-orange-400" />
                    <span>{feat}</span>
                  </li>
                ))}
              </ul>

              <button
                type="button"
                disabled={active || loading}
                onClick={() => onSelectTier(item.tier)}
                className={clsx(
                  'otzi-pressable mt-3.5 inline-flex min-h-[42px] w-full items-center justify-center rounded-xl px-4 text-xs font-semibold',
                  active
                    ? 'border border-white/10 bg-white/[0.04] text-stone-400'
                    : isPro
                      ? 'bg-[#ea580c] text-white shadow-[0_6px_18px_-6px_rgba(234,88,12,0.8)]'
                      : 'border border-white/[0.14] bg-white/[0.06] text-[#faf7f2]'
                )}
              >
                {active
                  ? `Plano atual (${item.label})`
                  : item.tier === 'demo'
                    ? 'Voltar ao Demo'
                    : plan.billingMode === 'mercadopago'
                      ? `Pagar ${item.label} (Pix / Cartão)`
                      : `Ativar ${item.label}`}
              </button>
            </div>
          );
        })}

        {onTrySample ? (
          <button
            type="button"
            onClick={onTrySample}
            className="otzi-pressable otzi-hover-surface inline-flex min-h-[40px] w-full items-center justify-center gap-2 rounded-2xl border border-orange-500/35 bg-orange-950/20 px-3.5 py-2.5 text-center text-xs font-semibold leading-snug text-orange-200"
          >
            <Sparkles className="h-3.5 w-3.5 shrink-0 text-orange-400" />
            <span>Sem foto? Testar os 6 estilos com arte exemplo</span>
          </button>
        ) : null}

        <div className="rounded-2xl border border-white/[0.07] bg-white/[0.02] p-3.5 text-center">
          <p className="text-[11px] leading-relaxed text-stone-400">
            {plan.billingMode === 'mercadopago'
              ? 'Pagamento seguro via Mercado Pago · Pix instantâneo ou Cartão.'
              : 'Preparado para cobrança Web via Mercado Pago (Pix & Cartão).'}
          </p>
          <button
            type="button"
            disabled={restoring}
            onClick={onSyncBilling}
            className="otzi-pressable otzi-hover-surface mt-2.5 inline-flex min-h-[38px] items-center justify-center gap-1.5 rounded-xl border border-white/[0.1] bg-black/40 px-3.5 text-xs font-semibold text-stone-200 disabled:opacity-50"
          >
            <RefreshCw
              className={clsx(
                'h-3.5 w-3.5 text-orange-400',
                restoring && 'animate-spin'
              )}
            />
            <span>Já pagou? Verificar pagamento</span>
          </button>

          {onOpenLegal ? (
            <div className="mt-3 flex flex-wrap items-center justify-center gap-x-3 gap-y-1 text-[10.5px] text-stone-500">
              <button
                type="button"
                onClick={() => onOpenLegal('terms')}
                className="underline decoration-stone-700 underline-offset-2 hover:text-stone-300"
              >
                Termos de Uso
              </button>
              <span aria-hidden="true">·</span>
              <button
                type="button"
                onClick={() => onOpenLegal('privacy')}
                className="underline decoration-stone-700 underline-offset-2 hover:text-stone-300"
              >
                Privacidade (LGPD)
              </button>
            </div>
          ) : null}
        </div>
      </div>
    </StudioDialog>
  );
}
