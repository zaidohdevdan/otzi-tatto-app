import React, { useCallback, useEffect, useState } from 'react';
import { toast } from 'sonner';
import type { AuthMode } from '@/features/auth/AuthDrawer';
import {
  DEFAULT_DEMO_PLAN,
  confirmPasswordReset,
  createBillingCheckout,
  deleteAccount,
  fetchMe,
  fetchPlan,
  logoutAccount,
  requestPasswordReset,
  StencilApiError,
  subscribePlan,
  syncBilling,
} from '@/lib/stencilApi';
import { AuthUser, PlanStatus, PlanTier } from '@/lib/types';

export interface StudioWorkflowActions {
  reprocessIfActive: () => void;
  retakeIfStudio: () => void;
}

interface UseSessionAndBillingOptions {
  studioActionsRef: React.RefObject<StudioWorkflowActions>;
}

export function useSessionAndBilling({
  studioActionsRef,
}: UseSessionAndBillingOptions) {
  const [user, setUser] = useState<AuthUser | null>(null);
  const [plan, setPlan] = useState<PlanStatus>(DEFAULT_DEMO_PLAN);

  const [authMounted, setAuthMounted] = useState(false);
  const [authOpen, setAuthOpen] = useState(false);
  const [authMode, setAuthMode] = useState<AuthMode>('login');
  const [authReason, setAuthReason] = useState<string | null>(null);
  const [authNotice, setAuthNotice] = useState<string | null>(null);
  const [authError, setAuthError] = useState<string | null>(null);
  const [authLoading, setAuthLoading] = useState(false);
  const [resetToken, setResetToken] = useState<string | null>(null);

  const [paywallMounted, setPaywallMounted] = useState(false);
  const [paywallOpen, setPaywallOpen] = useState(false);
  const [paywallReason, setPaywallReason] = useState<string | null>(null);
  const [subscribing, setSubscribing] = useState(false);
  const [pendingTier, setPendingTier] = useState<PlanTier | null>(null);
  const [syncingBilling, setSyncingBilling] = useState(false);

  // Hydrate authenticated HttpOnly cookie session + plan status on boot,
  // capture password-reset fragment tokens, and reconcile Mercado Pago returns.
  useEffect(() => {
    let mounted = true;
    const url = new URL(window.location.href);
    const paymentResult = url.searchParams.get('payment');
    let bootResetToken: string | null = null;
    if (url.hash.startsWith('#')) {
      const hashParams = new URLSearchParams(url.hash.slice(1));
      const hashTok = hashParams.get('reset_token');
      if (hashTok) {
        bootResetToken = hashTok;
        hashParams.delete('reset_token');
        const nextHash = hashParams.toString();
        url.hash = nextHash ? `#${nextHash}` : '';
      }
    }
    if (!bootResetToken) {
      const queryTok = url.searchParams.get('reset_token');
      if (queryTok) {
        bootResetToken = queryTok;
        url.searchParams.delete('reset_token');
      }
    }
    if (paymentResult || bootResetToken) {
      url.searchParams.delete('payment');
      url.searchParams.delete('tier');
      url.searchParams.delete('collection_id');
      url.searchParams.delete('collection_status');
      url.searchParams.delete('payment_id');
      url.searchParams.delete('status');
      url.searchParams.delete('external_reference');
      url.searchParams.delete('payment_type');
      url.searchParams.delete('merchant_order_id');
      url.searchParams.delete('preference_id');
      url.searchParams.delete('site_id');
      url.searchParams.delete('processing_mode');
      url.searchParams.delete('merchant_account_id');
      window.history.replaceState(
        {},
        '',
        `${url.pathname}${url.search}${url.hash}`
      );
    }
    if (bootResetToken) {
      setResetToken(bootResetToken);
      setAuthMounted(true);
      setAuthMode('reset');
      setAuthReason(null);
      setAuthNotice(null);
      setAuthError(null);
      setAuthOpen(true);
    }

    void (async () => {
      let activeUser: AuthUser | null = null;
      let loadedPlan: PlanStatus | null = null;
      try {
        const me = await fetchMe();
        if (!mounted) return;
        if (me) {
          activeUser = me.user;
          loadedPlan = me.plan;
          setUser(me.user);
          setPlan(me.plan);
        }
      } catch {
        // Fallback cleanly to guest Demo plan.
      }
      if (!loadedPlan) {
        const guestPlan = await fetchPlan();
        if (!mounted) return;
        setPlan(guestPlan);
      }

      if (!mounted || !paymentResult) return;
      if (paymentResult === 'success') {
        if (activeUser) {
          try {
            const synced = await syncBilling();
            if (!mounted) return;
            setPlan(synced);
            if (synced.tier !== 'demo') {
              toast.success(
                `Assinatura ${synced.entitlements.label} confirmada!`
              );
            } else {
              toast.message(
                'Pagamento aprovado! Se ainda aparecer Demo, toque em Verificar pagamento no SAC.'
              );
            }
          } catch {
            toast.message(
              'Pagamento recebido! Confirme seu status em Verificar pagamento no SAC.'
            );
          }
        }
      } else if (paymentResult === 'pending') {
        toast.message(
          'Pagamento em análise/aguardando compensação do Pix. Assim que confirmar, seu plano será liberado.'
        );
      } else if (paymentResult === 'failure') {
        toast.error(
          'O pagamento não foi concluído. Você pode tentar novamente quando quiser.'
        );
      }
    })();

    return () => {
      mounted = false;
    };
  }, []);

  const openAuth = useCallback((mode: AuthMode = 'login', reason?: string) => {
    setAuthMounted(true);
    setAuthMode(mode);
    setAuthReason(reason ?? null);
    setAuthNotice(null);
    setAuthError(null);
    setAuthOpen(true);
  }, []);

  const openPaywall = useCallback((reason?: string) => {
    setPaywallMounted(true);
    setPaywallReason(reason ?? null);
    setPaywallOpen(true);
  }, []);

  const handleSessionExpired = useCallback(() => {
    setUser(null);
    openAuth(
      'login',
      'Sua sessão expirou. Entre novamente para usar os recursos de IA.'
    );
  }, [openAuth]);

  const completeAuth = useCallback(
    async (call: Promise<{ user: AuthUser; plan: PlanStatus }>) => {
      setAuthLoading(true);
      setAuthError(null);
      try {
        const res = await call;
        setUser(res.user);
        setPlan(res.plan);
        setAuthReason(null);
        setAuthOpen(false);
        toast.success(`Bem-vindo, ${res.user.name.split(/\s+/)[0]}!`);

        if (pendingTier && pendingTier !== 'demo') {
          const requested = pendingTier;
          setPendingTier(null);
          const effectiveBillingMode = res.plan.billingMode ?? plan.billingMode;
          if (effectiveBillingMode === 'mercadopago') {
            const checkout = await createBillingCheckout(requested);
            toast.message('Redirecionando para o checkout do Mercado Pago…');
            window.location.assign(checkout.checkoutUrl);
            return;
          }
          const nextPlan = await subscribePlan(requested);
          setPlan(nextPlan);
          setPaywallOpen(false);
          studioActionsRef.current.reprocessIfActive();
          return;
        }

        if (!res.plan.entitlements.watermark) {
          studioActionsRef.current.reprocessIfActive();
        }
      } catch (err: unknown) {
        setAuthError(
          err instanceof StencilApiError
            ? err.message
            : 'Não foi possível autenticar.'
        );
      } finally {
        setAuthLoading(false);
      }
    },
    [pendingTier, plan.billingMode, studioActionsRef]
  );

  const handleSelectTier = useCallback(
    async (tier: PlanTier) => {
      if (tier !== 'demo' && !user) {
        setPendingTier(tier);
        setPaywallOpen(false);
        openAuth(
          'register',
          `Crie uma conta ou entre para ativar o plano ${tier.toUpperCase()}.`
        );
        return;
      }
      setSubscribing(true);
      try {
        if (tier !== 'demo' && plan.billingMode === 'mercadopago') {
          const checkout = await createBillingCheckout(tier);
          toast.message('Redirecionando para o checkout do Mercado Pago…');
          window.location.assign(checkout.checkoutUrl);
          return;
        }
        const nextPlan = await subscribePlan(tier);
        setPlan(nextPlan);
        setPaywallOpen(false);
        toast.success(`Plano ${nextPlan.entitlements.label} ativado.`);
        studioActionsRef.current.reprocessIfActive();
      } catch (err: unknown) {
        toast.error(
          err instanceof StencilApiError
            ? err.message
            : 'Não foi possível atualizar a assinatura.'
        );
      } finally {
        setSubscribing(false);
      }
    },
    [user, plan.billingMode, openAuth, studioActionsRef]
  );

  const handleSyncBilling = useCallback(async () => {
    setSyncingBilling(true);
    try {
      const synced = await syncBilling();
      setPlan(synced);
      toast.success(
        synced.tier !== 'demo'
          ? `Assinatura ${synced.entitlements.label} confirmada.`
          : 'Verificado: conta no plano Demo.'
      );
      studioActionsRef.current.reprocessIfActive();
    } catch (err: unknown) {
      toast.error(
        err instanceof StencilApiError
          ? err.message
          : 'Não foi possível verificar o pagamento.'
      );
    } finally {
      setSyncingBilling(false);
    }
  }, [studioActionsRef]);

  const handleLogout = useCallback(async () => {
    await logoutAccount();
    setUser(null);
    setPendingTier(null);
    setPlan(DEFAULT_DEMO_PLAN);
    setAuthOpen(false);
    toast.message('Sessão encerrada com segurança.');
    studioActionsRef.current.retakeIfStudio();
  }, [studioActionsRef]);

  const handleDeleteAccount = useCallback(async () => {
    try {
      await deleteAccount();
      setUser(null);
      setPlan(DEFAULT_DEMO_PLAN);
      setAuthOpen(false);
      toast.success('Conta e dados excluídos permanentemente.');
      studioActionsRef.current.retakeIfStudio();
    } catch (err: unknown) {
      toast.error(
        err instanceof StencilApiError
          ? err.message
          : 'Não foi possível excluir a conta.'
      );
    }
  }, [studioActionsRef]);

  const handleRequestReset = useCallback(async (email: string) => {
    setAuthLoading(true);
    setAuthError(null);
    setAuthNotice(null);
    try {
      const message = await requestPasswordReset(email);
      setAuthNotice(message);
      toast.success('Solicitação processada! Verifique sua caixa de entrada.');
    } catch (err: unknown) {
      setAuthError(
        err instanceof StencilApiError
          ? err.message
          : 'Não foi possível solicitar a recuperação de senha.'
      );
    } finally {
      setAuthLoading(false);
    }
  }, []);

  const handleConfirmReset = useCallback(
    async (input: { token: string; newPassword: string }) => {
      setAuthLoading(true);
      setAuthError(null);
      setAuthNotice(null);
      try {
        const message = await confirmPasswordReset(
          input.token,
          input.newPassword
        );
        setResetToken(null);
        setAuthMode('login');
        setAuthReason(null);
        setAuthNotice(message);
        toast.success('Senha atualizada! Entre com sua nova senha.');
      } catch (err: unknown) {
        setAuthError(
          err instanceof StencilApiError
            ? err.message
            : 'Não foi possível redefinir a senha.'
        );
      } finally {
        setAuthLoading(false);
      }
    },
    []
  );

  return {
    user,
    plan,
    setPlan,
    authMounted,
    authOpen,
    setAuthOpen,
    authMode,
    authReason,
    authNotice,
    authError,
    authLoading,
    resetToken,
    paywallMounted,
    paywallOpen,
    setPaywallOpen,
    paywallReason,
    subscribing,
    syncingBilling,
    openAuth,
    openPaywall,
    handleSessionExpired,
    completeAuth,
    handleSelectTier,
    handleSyncBilling,
    handleLogout,
    handleDeleteAccount,
    handleRequestReset,
    handleConfirmReset,
  };
}
