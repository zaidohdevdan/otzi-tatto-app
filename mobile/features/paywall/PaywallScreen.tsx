import React from 'react';
import { Pressable, ScrollView, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import {
  Check,
  Crown,
  Lock,
  LogOut,
  RotateCcw,
  Sparkles,
  User as UserIcon,
  X,
} from 'lucide-react-native';
import { Button, OtziLogo, StudioBackdrop, Text } from '@/components/ui';
import { AuthUser, PlanEntitlements, PlanStatus, PlanTier } from '@/lib/types';
import { cn } from '@/lib/utils';

export interface PaywallScreenProps {
  plan: PlanStatus;
  user?: AuthUser | null;
  loading?: boolean;
  restoring?: boolean;
  error?: string | null;
  restoreMessage?: string | null;
  reason?: string | null;
  onOpenAuth?: () => void;
  onLogout?: () => void;
  onRestorePurchases?: () => void;
  onSelectTier: (tier: PlanTier) => void;
  onClose: () => void;
}

const PLAN_FEATURES: Record<PlanTier, string[]> = {
  demo: [
    'Molde Lineart em fundo branco',
    'Visualização com marca d’água e bloqueio de imagem',
    '3 extrações da pele (IA) por dia',
  ],
  plus: [
    'Remove marca d’água e desbloqueia a imagem',
    'Todos os 6 estilos de estúdio (P&B, Colorido, Pontilhado, Lineart, Blackwork, Dotwork)',
    'Download na galeria, compartilhamento e impressão térmica 58/80 mm',
    '100 extrações da pele (IA) por dia',
  ],
  pro: [
    'Tudo do plano Plus liberado',
    'Extração HD Estúdio IA (reconstrução 2D limpa em foto de pele)',
    '500 extrações da pele (IA) por dia',
    'Prioridade máxima no processamento do ateliê',
  ],
};

function renderTierIcon(tier: PlanTier, active: boolean) {
  if (tier === 'pro') {
    return <Crown size={18} color={active ? '#fb923c' : '#f59e0b'} />;
  }
  if (tier === 'plus') {
    return <Sparkles size={18} color={active ? '#fb923c' : '#e4e4e7'} />;
  }
  return <Lock size={16} color="#a1a1aa" />;
}

function formatExpirationDate(raw?: string | null): string | null {
  if (!raw) return null;
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return null;
  return d.toLocaleDateString('pt-BR');
}

export function PaywallScreen({
  plan,
  user = null,
  loading = false,
  restoring = false,
  error = null,
  restoreMessage = null,
  reason = null,
  onOpenAuth,
  onLogout,
  onRestorePurchases,
  onSelectTier,
  onClose,
}: PaywallScreenProps) {
  const plans: PlanEntitlements[] = plan.plans;
  const formattedExp = formatExpirationDate(plan.expiresAt);
  const subStatusBanner =
    plan.tier !== 'demo'
      ? plan.subscriptionStatus === 'canceled'
        ? formattedExp
          ? `Renovação cancelada · acesso ativo até ${formattedExp}`
          : 'Renovação cancelada · acesso ativo até o fim do período'
        : plan.subscriptionStatus === 'billing_issue'
          ? 'Problema na cobrança · atualize seu método de pagamento na loja'
          : formattedExp
            ? `Assinatura ${plan.entitlements.label} ativa · renova em ${formattedExp}`
            : null
      : null;

  return (
    <SafeAreaView className="flex-1 bg-[#070607] px-5 pb-5 pt-3">
      <StudioBackdrop variant="intimate" />

      {/* Top Header */}
      <View className="mb-3 flex-row items-center justify-between">
        <View className="flex-row items-center gap-2.5">
          <OtziLogo size="md" showAura={false} />
          <View>
            <Text className="font-sans-semibold text-[10px] uppercase tracking-[2.5px] text-stone-400">
              ÖTZI TATTOO SAAS
            </Text>
            <Text variant="display" className="text-2xl leading-none">
              ESCOLHA SEU PLANO
            </Text>
          </View>
        </View>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel="Fechar tela de planos"
          onPress={onClose}
          className="h-10 w-10 items-center justify-center rounded-full border border-stone-800 bg-[#111012] active:opacity-80"
        >
          <X size={18} color="#e7e5e4" />
        </Pressable>
      </View>

      {reason ? (
        <View className="mb-3 rounded-xl border border-orange-500/45 bg-orange-950/35 px-3.5 py-2.5">
          <Text className="font-sans-medium text-xs leading-5 text-orange-200">
            {reason}
          </Text>
        </View>
      ) : null}

      {error ? (
        <View
          accessible
          accessibilityRole="alert"
          className="mb-3 rounded-xl border border-red-700/60 bg-red-950/60 px-3.5 py-2.5"
        >
          <Text className="font-sans-medium text-xs text-red-200">{error}</Text>
        </View>
      ) : null}

      {restoreMessage ? (
        <View className="mb-3 rounded-xl border border-emerald-700/60 bg-emerald-950/45 px-3.5 py-2.5">
          <Text className="font-sans-medium text-xs text-emerald-200">
            {restoreMessage}
          </Text>
        </View>
      ) : null}

      {subStatusBanner ? (
        <View className="mb-3 rounded-xl border border-stone-700/80 bg-[#141216] px-3.5 py-2">
          <Text className="font-sans-medium text-xs text-stone-200">
            {subStatusBanner}
          </Text>
        </View>
      ) : null}

      <ScrollView
        showsVerticalScrollIndicator={false}
        contentContainerStyle={{ gap: 12, paddingBottom: 16 }}
      >
        {user ? (
          <View className="flex-row items-center justify-between rounded-2xl border border-stone-800 bg-[#111012] px-3.5 py-2.5">
            <View className="flex-row items-center gap-2.5">
              <UserIcon size={16} color="#fb923c" />
              <View>
                <Text className="font-sans-semibold text-xs text-[#faf7f2]">
                  {user.name}
                </Text>
                <Text className="font-sans text-[11px] text-stone-400">
                  {user.email}
                </Text>
              </View>
            </View>
            {onLogout ? (
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="Sair da conta"
                onPress={onLogout}
                className="flex-row items-center gap-1 rounded-lg border border-stone-700 px-2.5 py-1.5 active:opacity-80"
              >
                <LogOut size={12} color="#e7e5e4" />
                <Text className="font-sans-semibold text-[11px] text-stone-200">
                  Sair
                </Text>
              </Pressable>
            ) : null}
          </View>
        ) : onOpenAuth ? (
          <View className="flex-row items-center justify-between gap-2 rounded-2xl border border-stone-800 bg-[#111012] px-3.5 py-2.5">
            <Text className="flex-1 font-sans text-xs text-stone-300">
              Modo visitante · Entre para vincular sua assinatura
            </Text>
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="Entrar ou criar conta"
              onPress={onOpenAuth}
              className="rounded-lg border border-orange-500/60 bg-orange-950/40 px-3 py-1.5 active:opacity-80"
            >
              <Text className="font-sans-semibold text-[11px] text-orange-200">
                Entrar / Criar conta
              </Text>
            </Pressable>
          </View>
        ) : null}

        {plans.map((item) => {
          const isCurrent = plan.tier === item.tier;
          const isPro = item.tier === 'pro';
          const features = PLAN_FEATURES[item.tier];
          const ctaLabel = isCurrent
            ? `Plano atual (${item.label})`
            : item.tier === 'demo'
              ? 'Usar modo Demo'
              : `Assinar ${item.label}`;

          return (
            <View
              key={item.tier}
              className={cn(
                'rounded-2xl border p-4',
                isPro
                  ? 'border-orange-500/75 bg-[#15100d]'
                  : isCurrent
                    ? 'border-stone-500/80 bg-[#121114]'
                    : 'border-stone-800/90 bg-[#0d0c0e]'
              )}
            >
              <View className="flex-row items-center justify-between">
                <View className="flex-row items-center gap-2">
                  {renderTierIcon(item.tier, isCurrent)}
                  <Text
                    variant="display"
                    className="text-2xl tracking-wider text-[#faf7f2]"
                  >
                    {item.label.toUpperCase()}
                  </Text>
                </View>

                <View className="flex-row items-center gap-2">
                  {isPro ? (
                    <View className="rounded-md border border-orange-500/60 bg-orange-600/20 px-2 py-0.5">
                      <Text className="font-sans-bold text-[10px] uppercase tracking-wider text-orange-300">
                        RECOMENDADO
                      </Text>
                    </View>
                  ) : null}
                  {isCurrent ? (
                    <View className="rounded-md border border-emerald-600/50 bg-emerald-950/50 px-2 py-0.5">
                      <Text className="font-sans-bold text-[10px] uppercase tracking-wider text-emerald-300">
                        ATIVO
                      </Text>
                    </View>
                  ) : null}
                </View>
              </View>

              <Text className="mt-1 font-sans-bold text-lg text-[#faf7f2]">
                {item.priceMonthlyBrl}
              </Text>

              <View className="mt-3 gap-1.5">
                {features.map((feat) => (
                  <View key={feat} className="flex-row items-start gap-2">
                    <Check
                      size={14}
                      color={item.tier === 'demo' ? '#71717a' : '#fb923c'}
                      style={{ marginTop: 2 }}
                    />
                    <Text className="flex-1 font-sans text-xs leading-4 text-stone-300">
                      {feat}
                    </Text>
                  </View>
                ))}
              </View>

              <View className="mt-4">
                <Button
                  label={ctaLabel}
                  variant={isPro ? 'primary' : 'outline'}
                  loading={loading}
                  disabled={loading || restoring || isCurrent}
                  onPress={() => onSelectTier(item.tier)}
                  accessibilityLabel={ctaLabel}
                />
              </View>
            </View>
          );
        })}

        <View className="mt-2 items-center gap-2.5 px-2 pt-1">
          {onRestorePurchases ? (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="Restaurar compras"
              disabled={loading || restoring}
              onPress={onRestorePurchases}
              className="flex-row items-center gap-1.5 rounded-xl border border-stone-800 bg-[#111012] px-4 py-2.5 active:opacity-80"
            >
              <RotateCcw size={14} color="#e7e5e4" />
              <Text className="font-sans-semibold text-xs text-stone-200">
                {restoring ? 'Restaurando...' : 'Restaurar compras'}
              </Text>
            </Pressable>
          ) : null}

          <Text className="text-center font-sans text-[11px] leading-4 text-stone-500">
            Assinatura mensal com renovação automática. Cancele a qualquer
            momento nas configurações da App Store ou Google Play.
          </Text>
        </View>
      </ScrollView>
    </SafeAreaView>
  );
}
