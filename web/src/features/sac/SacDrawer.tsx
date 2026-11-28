import {
  CheckCircle2,
  ExternalLink,
  Headset,
  RefreshCw,
  ShieldCheck,
} from 'lucide-react';
import clsx from 'clsx';
import { StudioDialog } from '@/components/StudioDialog';
import type { LegalDoc } from '@/features/legal/LegalDrawer';
import { AuthUser, PlanStatus } from '@/lib/types';

export interface SacDrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  user: AuthUser | null;
  plan: PlanStatus;
  syncing: boolean;
  onSyncBilling: () => void;
  onOpenAuth: () => void;
  onOpenLegal?: (doc: LegalDoc) => void;
}

const RAW_SUPPORT_URL = (
  import.meta.env.VITE_SUPPORT_WHATSAPP_URL ?? ''
).trim();
const SAFE_SUPPORT_URL = RAW_SUPPORT_URL.startsWith('https://')
  ? RAW_SUPPORT_URL
  : '';

export function SacDrawer({
  open,
  onOpenChange,
  user,
  plan,
  syncing,
  onSyncBilling,
  onOpenAuth,
  onOpenLegal,
}: SacDrawerProps) {
  return (
    <StudioDialog
      open={open}
      onOpenChange={onOpenChange}
      eyebrow="ATENDIMENTO & VERIFICAÇÃO"
      title="SAC ÖTZI STUDIO"
      description="Consulte o status do seu plano ou valide um pagamento imediatamente."
    >
      <div className="space-y-3.5 sm:space-y-4">
        {/* Live subscription & payment verification panel */}
        <div className="rounded-2xl border border-white/[0.08] bg-white/[0.03] p-3.5 sm:p-4">
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <ShieldCheck className="h-4 w-4 shrink-0 text-emerald-400" />
              <span className="truncate text-xs font-semibold uppercase tracking-wider text-stone-300">
                Status da Assinatura
              </span>
            </div>
            <span className="shrink-0 rounded-full border border-orange-500/40 bg-orange-950/40 px-2.5 py-0.5 text-[11px] font-bold uppercase text-orange-300">
              {plan.entitlements.label}
            </span>
          </div>

          <div className="mt-3 space-y-1 text-xs text-stone-400">
            <p className="tabular-nums">
              {plan.quotaWindow === 'lifetime' || plan.tier === 'demo' ? (
                <>
                  Créditos gratuitos de IA:{' '}
                  <strong className="text-stone-200">
                    {plan.aiRemainingPeriod ?? plan.aiRemainingToday} /{' '}
                    {plan.entitlements.monthlyAiQuota ?? 2}
                  </strong>
                </>
              ) : (
                <>
                  Créditos IA do mês:{' '}
                  <strong className="text-stone-200">
                    {plan.aiRemainingPeriod ?? plan.aiRemainingToday} /{' '}
                    {plan.entitlements.monthlyAiQuota ?? 60}
                  </strong>{' '}
                  · hoje: {plan.aiRemainingToday}/
                  {plan.entitlements.dailyAiQuota}
                </>
              )}
            </p>
            <p>
              Provedor de cobrança:{' '}
              <strong className="text-stone-200">
                {plan.provider || plan.billingMode || 'mock'}
              </strong>
            </p>
          </div>

          {user ? (
            <button
              type="button"
              disabled={syncing}
              onClick={onSyncBilling}
              className="otzi-pressable otzi-hover-lift mt-3.5 inline-flex min-h-[42px] w-full items-center justify-center gap-2 rounded-xl bg-[#ea580c] px-3.5 py-2 text-center text-xs font-semibold leading-snug text-white disabled:opacity-60"
            >
              <RefreshCw
                className={clsx(
                  'h-3.5 w-3.5 shrink-0',
                  syncing && 'animate-spin'
                )}
              />
              <span>
                {syncing
                  ? 'Consultando status…'
                  : 'Verificar pagamento / sincronizar plano'}
              </span>
            </button>
          ) : (
            <button
              type="button"
              onClick={onOpenAuth}
              className="otzi-pressable otzi-hover-surface mt-3.5 inline-flex min-h-[42px] w-full items-center justify-center gap-2 rounded-xl border border-orange-500/45 bg-orange-950/35 px-3.5 py-2 text-center text-xs font-semibold leading-snug text-orange-200"
            >
              <span>Entrar na conta para verificar pagamento</span>
            </button>
          )}
        </div>

        {/* Helpful Studio SAC FAQ */}
        <div className="space-y-2">
          <h3 className="text-[11px] font-semibold uppercase tracking-[0.2em] text-stone-400">
            Dúvidas Frequentes
          </h3>
          {[
            {
              q: 'Paguei via Pix / Mercado Pago e ainda aparece Demo?',
              a: 'Toque no botão "Verificar pagamento" acima após entrar com o mesmo e-mail da compra para sincronizar imediatamente.',
            },
            {
              q: 'Como tirar o melhor decalque de uma foto na pele?',
              a: 'Toque em "Extrair arte da pele (IA)" para remover pele, pelos e fundo automaticamente, depois compare usando o slider Antes/Depois.',
            },
            {
              q: 'O arquivo baixado sai roxo quando ativo o Carbono Roxo?',
              a: 'Não! O modo Carbono Roxo e Dark são simuladores visuais da mesa de luz. O PNG baixado sempre sai limpo em preto 1-bit sobre fundo branco.',
            },
          ].map((item) => (
            <div
              key={item.q}
              className="rounded-xl border border-white/[0.07] bg-white/[0.02] p-3"
            >
              <p className="flex items-start gap-2 text-xs font-semibold text-stone-200">
                <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-orange-400" />
                <span>{item.q}</span>
              </p>
              <p className="mt-1 pl-5.5 text-[11px] leading-relaxed text-stone-400">
                {item.a}
              </p>
            </div>
          ))}
        </div>

        {SAFE_SUPPORT_URL ? (
          <a
            href={SAFE_SUPPORT_URL}
            target="_blank"
            rel="noopener noreferrer"
            className="otzi-pressable otzi-hover-surface inline-flex min-h-[44px] w-full items-center justify-center gap-2 rounded-xl border border-white/[0.12] bg-white/[0.04] px-4 text-xs font-semibold text-[#faf7f2]"
          >
            <Headset className="h-4 w-4 text-orange-400" />
            <span>Falar com atendente no WhatsApp</span>
            <ExternalLink className="h-3.5 w-3.5 text-stone-400" />
          </a>
        ) : null}

        {onOpenLegal ? (
          <div className="flex flex-wrap items-center justify-center gap-x-3 gap-y-1 border-t border-white/[0.07] pt-3 text-[11px] text-stone-500">
            <button
              type="button"
              onClick={() => onOpenLegal('privacy')}
              className="underline decoration-stone-700 underline-offset-2 hover:text-stone-300"
            >
              Política de Privacidade (LGPD)
            </button>
            <span aria-hidden="true">·</span>
            <button
              type="button"
              onClick={() => onOpenLegal('terms')}
              className="underline decoration-stone-700 underline-offset-2 hover:text-stone-300"
            >
              Termos de Uso
            </button>
          </div>
        ) : null}
      </div>
    </StudioDialog>
  );
}
