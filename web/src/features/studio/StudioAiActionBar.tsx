import { AlertTriangle, Scissors, Sparkles, Wand2 } from 'lucide-react';
import clsx from 'clsx';
import { AuthUser, PlanStatus, PlanTier, StencilResult } from '@/lib/types';

export interface StudioAiActionBarProps {
  stencil: StencilResult | null;
  loading: boolean;
  aiExtracting: boolean;
  hasAiCache: boolean;
  hasBgCache: boolean;
  planTier: PlanTier;
  plan?: PlanStatus;
  user: AuthUser | null;
  onExtractAI: () => void;
  onRemoveBgAI?: () => void;
  onUseOriginal: () => void;
}

export function StudioAiActionBar({
  stencil,
  loading,
  aiExtracting,
  hasAiCache,
  hasBgCache,
  planTier,
  plan,
  user,
  onExtractAI,
  onRemoveBgAI,
  onUseOriginal,
}: StudioAiActionBarProps) {
  return (
    <div className="border-b border-white/[0.06] px-3 py-1.5 min-[375px]:px-3.5">
      {stencil?.aiExtracted ? (
        <div
          className={clsx(
            'flex items-center justify-between gap-2 rounded-xl border px-2.5 py-1.5',
            stencil.aiFallback
              ? 'border-amber-500/40 bg-amber-950/30'
              : 'border-orange-500/35 bg-orange-950/25'
          )}
        >
          <div
            title={
              stencil.aiFallback
                ? 'A cota da IA generativa retornou 429 (limite atingido) e foi aplicado isolamento semântico local.'
                : undefined
            }
            className={clsx(
              'flex min-w-0 items-center gap-1.5 text-xs font-semibold',
              stencil.aiFallback ? 'text-amber-200' : 'text-orange-200'
            )}
          >
            {stencil.aiFallback ? (
              <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-400" />
            ) : (
              <Sparkles className="h-3.5 w-3.5 shrink-0 text-orange-400" />
            )}
            <span className="truncate">
              {stencil.aiFallback
                ? 'Isolamento local (cota IA atingida)'
                : stencil.hdExtracted
                  ? 'Arte isolada em HD Pro'
                  : 'Tatuagem isolada da pele'}
            </span>
          </div>
          <button
            type="button"
            disabled={loading || aiExtracting}
            onClick={onUseOriginal}
            className="otzi-pressable shrink-0 rounded-lg border border-white/15 bg-black/40 px-2 py-0.5 text-[10.5px] font-semibold text-stone-200 disabled:opacity-50"
          >
            Ver original
          </button>
        </div>
      ) : stencil?.bgRemoved ? (
        <div
          className={clsx(
            'flex items-center justify-between gap-1.5 rounded-xl border px-2.5 py-1.5',
            stencil.aiFallback
              ? 'border-amber-500/40 bg-amber-950/30'
              : 'border-orange-500/35 bg-orange-950/25'
          )}
        >
          <div
            title={
              stencil.aiFallback
                ? 'A cota da IA generativa retornou 429 (limite atingido) e foi aplicada segmentação semântica local de fundo.'
                : undefined
            }
            className={clsx(
              'flex min-w-0 items-center gap-1.5 text-xs font-semibold',
              stencil.aiFallback ? 'text-amber-200' : 'text-orange-200'
            )}
          >
            {stencil.aiFallback ? (
              <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-400" />
            ) : (
              <Scissors className="h-3.5 w-3.5 shrink-0 text-orange-400" />
            )}
            <span className="truncate">
              {stencil.aiFallback
                ? 'Fundo removido (modo local)'
                : stencil.hdExtracted
                  ? 'Fundo removido (IA HD)'
                  : 'Fundo removido (IA)'}
            </span>
          </div>
          <div className="flex shrink-0 items-center gap-1">
            <button
              type="button"
              disabled={loading || aiExtracting}
              onClick={onExtractAI}
              aria-label="Extrair arte da pele com IA"
              className="otzi-pressable rounded-lg border border-orange-500/45 bg-orange-600/20 px-2 py-0.5 text-[10.5px] font-semibold text-orange-200 disabled:opacity-50"
            >
              Extrair pele
            </button>
            <button
              type="button"
              disabled={loading || aiExtracting}
              onClick={onUseOriginal}
              className="otzi-pressable rounded-lg border border-white/15 bg-black/40 px-2 py-0.5 text-[10.5px] font-semibold text-stone-200 disabled:opacity-50"
            >
              Ver original
            </button>
          </div>
        </div>
      ) : (
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            disabled={loading || aiExtracting || !stencil}
            onClick={onExtractAI}
            aria-label="Extrair arte da pele com IA"
            className="otzi-pressable flex min-w-0 flex-1 items-center justify-between gap-1.5 rounded-lg border border-orange-500/45 bg-gradient-to-r from-[#22150e] to-[#171115] px-2.5 py-1.5 text-left disabled:opacity-50"
          >
            <span className="flex min-w-0 items-center gap-1.5 text-xs font-semibold text-[#faf7f2]">
              <Wand2 className="h-3.5 w-3.5 shrink-0 text-orange-400" />
              <span className="truncate">
                {hasAiCache
                  ? 'Reabrir extração IA'
                  : planTier === 'pro'
                    ? 'Extrair da pele (IA HD)'
                    : 'Extrair da pele (IA)'}
              </span>
            </span>
            <span className="shrink-0 rounded bg-orange-600/25 px-1 py-0.2 text-[9px] font-bold uppercase tracking-wider text-orange-300">
              {planTier === 'pro' ? 'HD' : 'IA'}
            </span>
          </button>

          {onRemoveBgAI ? (
            <button
              type="button"
              disabled={loading || aiExtracting || !stencil}
              onClick={onRemoveBgAI}
              aria-label="Remover fundo com IA"
              className="otzi-pressable otzi-hover-surface inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-lg border border-white/[0.12] bg-white/[0.04] px-2.5 py-1.5 text-xs font-semibold text-stone-200 disabled:opacity-50"
            >
              <Scissors className="h-3.5 w-3.5 text-orange-400" />
              <span>{hasBgCache ? 'Sem fundo' : 'Fundo IA'}</span>
            </button>
          ) : null}

          {user && plan ? (
            <span
              title={
                plan.quotaWindow === 'lifetime' || planTier === 'demo'
                  ? `${plan.aiRemainingPeriod ?? plan.aiRemainingToday} de ${plan.entitlements.monthlyAiQuota ?? 2} créditos de IA restantes`
                  : `${plan.aiRemainingPeriod ?? plan.aiRemainingToday} de ${plan.entitlements.monthlyAiQuota ?? 60} créditos de IA restantes no mês`
              }
              className="hidden min-[360px]:inline-flex shrink-0 items-center rounded-md border border-white/[0.08] bg-white/[0.02] px-1.5 py-1 text-[10px] tabular-nums text-stone-400 whitespace-nowrap"
            >
              IA:{' '}
              <strong className="text-stone-200 font-semibold ml-0.5">
                {plan.aiRemainingPeriod ?? plan.aiRemainingToday}
              </strong>
              /
              {plan.quotaWindow === 'lifetime' || planTier === 'demo'
                ? (plan.entitlements.monthlyAiQuota ?? 2)
                : (plan.entitlements.monthlyAiQuota ?? 60)}
            </span>
          ) : null}
        </div>
      )}
    </div>
  );
}
