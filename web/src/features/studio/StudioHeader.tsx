import {
  Crown,
  Headset,
  RotateCcw,
  Sparkles,
  User as UserIcon,
} from 'lucide-react';
import clsx from 'clsx';
import {
  InkCoverageStatus,
  computePhysicalSizeCm,
  formatSizeCm,
} from '@/lib/stencilMetrics';
import { AuthUser, PlanTier, StencilResult } from '@/lib/types';

export interface StudioHeaderProps {
  headerTitle: string;
  stencil: StencilResult | null;
  scalePct: number;
  inkStatus: InkCoverageStatus | null;
  planTier: PlanTier;
  user: AuthUser | null;
  onRetake: () => void;
  onOpenSac: () => void;
  onOpenAuth: () => void;
  onOpenPaywall: (reason?: string) => void;
}

export function StudioHeader({
  headerTitle,
  stencil,
  scalePct,
  inkStatus,
  planTier,
  user,
  onRetake,
  onOpenSac,
  onOpenAuth,
  onOpenPaywall,
}: StudioHeaderProps) {
  const firstName = user?.name?.trim().split(/\s+/)[0] || '';
  const physicalSize = stencil
    ? computePhysicalSizeCm(stencil.widthPx, stencil.heightPx, scalePct)
    : null;

  return (
    <header className="safe-top z-20 shrink-0 border-b border-white/[0.07] bg-[#0a090c]/95 px-2.5 pb-2.5 min-[375px]:px-3 sm:px-5">
      <div className="flex h-9 w-full items-center justify-between gap-2 sm:h-10">
        <div className="flex min-w-0 flex-1 items-center gap-2 min-[375px]:gap-2.5">
          <button
            type="button"
            onClick={onRetake}
            aria-label="Refazer foto da arte"
            className="otzi-pressable otzi-hover-surface inline-flex h-8 sm:h-9 shrink-0 items-center gap-1.5 rounded-xl border border-white/[0.1] bg-white/[0.04] px-2.5 text-xs font-semibold text-stone-200"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            <span className="hidden min-[360px]:inline">Refazer</span>
          </button>

          <div className="min-w-0 flex-1 flex flex-col justify-center">
            <div className="flex items-center gap-1.5 min-w-0">
              <h1 className="truncate font-display text-base tracking-wider text-[#faf7f2] min-[375px]:text-lg sm:text-xl leading-none">
                {headerTitle}
              </h1>
              {stencil?.aiExtracted ? (
                <span className="inline-flex shrink-0 items-center gap-1 rounded-full border border-orange-500/40 bg-orange-950/50 px-1.5 py-0.5 text-[9px] font-bold uppercase tracking-wider text-orange-300">
                  <Sparkles className="h-2.5 w-2.5" />
                  {stencil.hdExtracted ? 'HD' : 'IA'}
                </span>
              ) : null}
            </div>

            {stencil ? (
              <div
                title={
                  stencil.processingMs
                    ? `Tempo de processamento: ${stencil.processingMs} ms`
                    : undefined
                }
                className="mt-0.5 flex items-center gap-1.5 text-[10.5px] tabular-nums text-stone-400 overflow-hidden whitespace-nowrap text-ellipsis leading-tight"
              >
                {physicalSize ? (
                  <span className="shrink-0">
                    {formatSizeCm(physicalSize.widthCm, physicalSize.heightCm)}
                  </span>
                ) : null}
                {inkStatus && stencil.inkCoveragePct !== undefined ? (
                  <>
                    <span className="text-stone-600">·</span>
                    <span
                      className={clsx(
                        'truncate font-medium',
                        inkStatus.tone === 'emerald' && 'text-emerald-400',
                        inkStatus.tone === 'amber' && 'text-amber-400',
                        inkStatus.tone === 'red' && 'text-red-400'
                      )}
                    >
                      {Math.round(stencil.inkCoveragePct)}% tinta ·{' '}
                      {inkStatus.label}
                    </span>
                  </>
                ) : null}
              </div>
            ) : null}
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1 min-[375px]:gap-1.5 sm:gap-2">
          <button
            type="button"
            onClick={onOpenSac}
            aria-label="Suporte e verificação de pagamento"
            className="otzi-pressable otzi-hover-surface inline-flex h-8 w-8 items-center justify-center gap-1.5 rounded-full border border-white/[0.08] bg-white/[0.03] text-[11px] font-medium text-stone-300 sm:h-9 sm:w-auto sm:px-3"
          >
            <Headset className="h-3.5 w-3.5 text-stone-400" />
            <span className="hidden sm:inline">SAC</span>
          </button>

          <button
            type="button"
            onClick={onOpenAuth}
            aria-label={user ? `Conta ${firstName}` : 'Entrar ou criar conta'}
            className="otzi-pressable otzi-hover-surface inline-flex h-8 w-8 items-center justify-center gap-1.5 rounded-full border border-white/[0.08] bg-white/[0.03] text-[11px] font-semibold text-stone-200 sm:h-9 sm:w-auto sm:px-3"
          >
            <UserIcon className="h-3.5 w-3.5 text-stone-400" />
            <span className="hidden sm:inline">
              {user ? firstName : 'Entrar'}
            </span>
          </button>

          <button
            type="button"
            onClick={() => onOpenPaywall()}
            aria-label={`Plano ${planTier}`}
            className="otzi-pressable inline-flex h-8 items-center gap-1 rounded-full border border-orange-500/45 bg-[#1b130e] px-2.5 text-[10.5px] font-bold uppercase tracking-wider text-orange-300 sm:h-9 sm:gap-1.5 sm:px-3 sm:text-[11px]"
          >
            {planTier === 'pro' ? (
              <Crown className="h-3.5 w-3.5 text-orange-400" />
            ) : (
              <Sparkles className="h-3.5 w-3.5 text-orange-400" />
            )}
            <span>{planTier.toUpperCase()}</span>
          </button>
        </div>
      </div>
    </header>
  );
}
