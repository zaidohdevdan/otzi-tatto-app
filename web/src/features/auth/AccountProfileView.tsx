import { useState } from 'react';
import { LogOut, RefreshCw, Trash2 } from 'lucide-react';
import { maskEmail } from '@/lib/stencilMetrics';
import { AuthUser, PlanStatus } from '@/lib/types';

export interface AccountProfileViewProps {
  user: AuthUser;
  plan: PlanStatus;
  loading: boolean;
  onSyncBilling: () => void;
  onLogout: () => void;
  onDeleteAccount: () => void;
}

export function AccountProfileView({
  user,
  plan,
  loading,
  onSyncBilling,
  onLogout,
  onDeleteAccount,
}: AccountProfileViewProps) {
  const [holdingDelete, setHoldingDelete] = useState(false);

  return (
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
              / {plan.entitlements.monthlyAiQuota ?? 2} (teste único da conta)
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
              clipPath: holdingDelete ? 'inset(0 0% 0 0)' : 'inset(0 100% 0 0)',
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
  );
}
