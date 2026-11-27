import './global.css';
import React, { useCallback, useEffect, useRef, useState } from 'react';
import { StatusBar } from 'expo-status-bar';
import { useFonts } from 'expo-font';
import { BebasNeue_400Regular } from '@expo-google-fonts/bebas-neue';
import {
  Inter_400Regular,
  Inter_500Medium,
  Inter_600SemiBold,
  Inter_700Bold,
} from '@expo-google-fonts/inter';
import { ActivityIndicator, LogBox, View } from 'react-native';
import { SafeAreaProvider } from 'react-native-safe-area-context';
import { AuthMode, AuthScreen } from '@/features/auth/AuthScreen';
import { HomeScreen } from '@/features/capture/HomeScreen';
import { PaywallScreen } from '@/features/paywall/PaywallScreen';
import { PreviewScreen } from '@/features/preview/PreviewScreen';
import { PrintScreen } from '@/features/print/PrintScreen';
import { SplashScreen } from '@/features/splash/SplashScreen';
import { loadPersistedSession, saveAuthSession } from '@/lib/sessionStorage';
import {
  initBilling,
  logoutBilling,
  purchasePlan,
  restorePurchases,
} from '@/lib/billing';
import {
  DEFAULT_DEMO_PLAN,
  extractTattooWithAI,
  fetchMe,
  fetchPlan,
  generateStencil,
  loginAccount,
  logoutAccount,
  registerAccount,
  reprocessStencil,
  setAuthToken,
  setClientId,
  StencilApiError,
} from '@/lib/stencilApi';
import {
  AppRoute,
  AuthUser,
  CapturedImage,
  PlanStatus,
  PlanTier,
  StencilParams,
  StencilResult,
} from '@/lib/types';

LogBox.ignoreLogs(['ImageBackground is deprecated']);

const DEFAULT_PARAMS: StencilParams = {
  threshold: 0,
  invert: false,
  printerWidthMm: 80,
  mode: 'studio_line',
  rotateDeg: 0,
  removeBg: false,
  scalePct: 100,
  strokeWidth: 0,
  crop: null,
  mirror: false,
  eraseStrokes: [],
};

export default function App() {
  const [fontsLoaded] = useFonts({
    BebasNeue_400Regular,
    Inter_400Regular,
    Inter_500Medium,
    Inter_600SemiBold,
    Inter_700Bold,
  });

  const [showSplash, setShowSplash] = useState(true);
  const [route, setRoute] = useState<AppRoute>('home');
  const [capturedImage, setCapturedImage] = useState<CapturedImage | null>(
    null
  );
  const [params, setParams] = useState<StencilParams>(DEFAULT_PARAMS);
  const [stencil, setStencil] = useState<StencilResult | null>(null);
  const [originalJobId, setOriginalJobId] = useState<string | null>(null);
  const [aiJobId, setAiJobId] = useState<string | null>(null);
  const [aiExtracting, setAiExtracting] = useState(false);
  const [processing, setProcessing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [plan, setPlan] = useState<PlanStatus>(DEFAULT_DEMO_PLAN);
  const [paywallReason, setPaywallReason] = useState<string | null>(null);
  const [previousRoute, setPreviousRoute] = useState<'home' | 'preview'>(
    'home'
  );
  const [subscribing, setSubscribing] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const [restoreMessage, setRestoreMessage] = useState<string | null>(null);
  const [paywallError, setPaywallError] = useState<string | null>(null);
  const [user, setUser] = useState<AuthUser | null>(null);
  const [authLoading, setAuthLoading] = useState(false);
  const [authError, setAuthError] = useState<string | null>(null);
  const [authReason, setAuthReason] = useState<string | null>(null);
  const [authInitialMode, setAuthInitialMode] = useState<AuthMode>('login');
  const [authReturnRoute, setAuthReturnRoute] = useState<
    'home' | 'preview' | 'paywall'
  >('home');
  const [pendingTier, setPendingTier] = useState<PlanTier | null>(null);
  const requestSeqRef = useRef(0);

  useEffect(() => {
    let active = true;
    void (async () => {
      const { deviceId, session } = await loadPersistedSession();
      if (!active) return;
      setClientId(deviceId);
      if (session?.token) {
        setAuthToken(session.token);
        setUser(session.user);
        try {
          const me = await fetchMe();
          if (!active) return;
          if (me.token) {
            setAuthToken(me.token);
            await saveAuthSession({ token: me.token, user: me.user });
          }
          setUser(me.user);
          setPlan(me.plan);
          void initBilling(me.user.id);
          return;
        } catch (err: unknown) {
          if (err instanceof StencilApiError && err.status === 401) {
            setAuthToken(null);
            if (active) setUser(null);
            await saveAuthSession(null);
          }
        }
      }
      const nextPlan = await fetchPlan();
      if (active) {
        setPlan(nextPlan);
        void initBilling(null);
      }
    })();
    return () => {
      active = false;
    };
  }, []);

  const runInitialProcessing = useCallback(
    async (image: CapturedImage, nextParams: StencilParams) => {
      const seq = ++requestSeqRef.current;
      setProcessing(true);
      setAiExtracting(false);
      setError(null);
      try {
        const result = await generateStencil(image, nextParams);
        if (seq !== requestSeqRef.current) return;
        setOriginalJobId(result.jobId);
        setAiJobId(null);
        setStencil(result);
      } catch (err: unknown) {
        if (seq !== requestSeqRef.current) return;
        setError(
          err instanceof StencilApiError
            ? err.message
            : 'Erro ao preparar o decalque.'
        );
      } finally {
        if (seq === requestSeqRef.current) {
          setProcessing(false);
        }
      }
    },
    []
  );

  const runReprocess = useCallback(
    async (
      nextParams: StencilParams,
      overrideTarget?: {
        jobId: string;
        isAi: boolean;
        aiProvider?: string;
      }
    ) => {
      if (!capturedImage) return;
      if (!stencil) {
        await runInitialProcessing(capturedImage, nextParams);
        return;
      }

      const targetJobId = overrideTarget?.jobId ?? stencil.jobId;
      const targetIsAi = overrideTarget?.isAi ?? Boolean(stencil.aiExtracted);
      const targetAiProvider = overrideTarget?.aiProvider ?? stencil.aiProvider;

      const seq = ++requestSeqRef.current;
      setProcessing(true);
      setAiExtracting(false);
      setError(null);
      try {
        const result = await reprocessStencil(
          targetJobId,
          capturedImage,
          nextParams
        );
        if (seq !== requestSeqRef.current) return;
        setStencil({
          ...result,
          aiExtracted: targetIsAi,
          ...(targetIsAi &&
          result.hdExtracted === undefined &&
          stencil.hdExtracted
            ? { hdExtracted: true }
            : {}),
          ...(targetIsAi && targetAiProvider
            ? { aiProvider: targetAiProvider }
            : {}),
        });
      } catch (err: unknown) {
        if (seq !== requestSeqRef.current) return;
        setError(
          err instanceof StencilApiError
            ? err.message
            : 'Erro ao atualizar o decalque.'
        );
      } finally {
        if (seq === requestSeqRef.current) {
          setProcessing(false);
        }
      }
    },
    [capturedImage, stencil, runInitialProcessing]
  );

  const handleImageCaptured = useCallback(
    (image: CapturedImage) => {
      setCapturedImage(image);
      setParams(DEFAULT_PARAMS);
      setStencil(null);
      setOriginalJobId(null);
      setAiJobId(null);
      setAiExtracting(false);
      setRoute('preview');
      void runInitialProcessing(image, DEFAULT_PARAMS);
    },
    [runInitialProcessing]
  );

  const handleChangeParams = useCallback(
    (next: StencilParams) => {
      const geometryChanged =
        next.rotateDeg !== params.rotateDeg ||
        next.crop !== params.crop ||
        next.mirror !== params.mirror ||
        next.scalePct !== params.scalePct;

      const sourceCropOrRotateChanged =
        next.rotateDeg !== params.rotateDeg || next.crop !== params.crop;
      if (!stencil?.aiExtracted && sourceCropOrRotateChanged && aiJobId) {
        setAiJobId(null);
      }

      const resolvedNext: StencilParams =
        geometryChanged && (next.eraseStrokes?.length ?? 0) > 0
          ? { ...next, eraseStrokes: [] }
          : next;

      const shouldReprocessImmediately =
        resolvedNext.invert !== params.invert ||
        resolvedNext.printerWidthMm !== params.printerWidthMm ||
        resolvedNext.mode !== params.mode ||
        resolvedNext.rotateDeg !== params.rotateDeg ||
        resolvedNext.removeBg !== params.removeBg ||
        resolvedNext.scalePct !== params.scalePct ||
        resolvedNext.strokeWidth !== params.strokeWidth ||
        resolvedNext.crop !== params.crop ||
        resolvedNext.mirror !== params.mirror ||
        resolvedNext.eraseStrokes !== params.eraseStrokes;
      setParams(resolvedNext);
      if (shouldReprocessImmediately) {
        void runReprocess(resolvedNext);
      }
    },
    [params, stencil?.aiExtracted, aiJobId, runReprocess]
  );

  const handleCommitThreshold = useCallback(
    (threshold: number) => {
      const next = { ...params, threshold };
      setParams(next);
      void runReprocess(next);
    },
    [params, runReprocess]
  );

  const openPaywall = useCallback(
    (reason?: string) => {
      setPreviousRoute(route === 'preview' ? 'preview' : 'home');
      setPaywallReason(reason ?? null);
      setPaywallError(null);
      setRestoreMessage(null);
      setRoute('paywall');
    },
    [route]
  );

  const openAuth = useCallback(
    (opts?: {
      mode?: AuthMode;
      reason?: string;
      returnTo?: 'home' | 'preview' | 'paywall';
    }) => {
      const fallbackReturn: 'home' | 'preview' | 'paywall' =
        route === 'paywall'
          ? 'paywall'
          : route === 'preview'
            ? 'preview'
            : 'home';
      setAuthInitialMode(opts?.mode ?? 'login');
      setAuthReason(opts?.reason ?? null);
      setAuthError(null);
      setAuthReturnRoute(opts?.returnTo ?? fallbackReturn);
      setRoute('auth');
    },
    [route]
  );

  const handleExtractAI = useCallback(async () => {
    if (!capturedImage || !stencil) return;
    if (!user) {
      openAuth({
        mode: 'register',
        reason:
          'Crie uma conta gratuita ou entre para extrair a arte da pele com IA.',
        returnTo: 'preview',
      });
      return;
    }
    const nextAiParams: StencilParams = {
      ...params,
      removeBg: false,
      rotateDeg: 0,
      crop: null,
      eraseStrokes: [],
    };

    if (aiJobId) {
      setParams(nextAiParams);
      await runReprocess(nextAiParams, {
        jobId: aiJobId,
        isAi: true,
        aiProvider: stencil.aiProvider,
      });
      return;
    }

    const sourceJobId = originalJobId ?? stencil.jobId;
    const seq = ++requestSeqRef.current;
    setProcessing(true);
    setAiExtracting(true);
    setError(null);
    try {
      const result = await extractTattooWithAI(
        sourceJobId,
        capturedImage,
        params
      );
      if (seq !== requestSeqRef.current) return;
      setAiJobId(result.jobId);
      setParams(nextAiParams);
      setStencil({ ...result, aiExtracted: true });
    } catch (err: unknown) {
      if (seq !== requestSeqRef.current) return;
      if (err instanceof StencilApiError && err.status === 401) {
        setAuthToken(null);
        setUser(null);
        void saveAuthSession(null);
        openAuth({
          mode: 'login',
          reason:
            'Sua sessão expirou. Entre novamente para usar a extração com IA.',
          returnTo: 'preview',
        });
        return;
      }
      setError(
        err instanceof StencilApiError
          ? err.message
          : 'Erro ao extrair o desenho com IA.'
      );
    } finally {
      if (seq === requestSeqRef.current) {
        setProcessing(false);
        setAiExtracting(false);
      }
    }
  }, [
    capturedImage,
    stencil,
    user,
    openAuth,
    params,
    aiJobId,
    originalJobId,
    runReprocess,
  ]);

  const handleUseOriginal = useCallback(async () => {
    if (!capturedImage || !originalJobId) return;
    const nextOrigParams: StencilParams = {
      ...params,
      eraseStrokes: [],
    };
    setParams(nextOrigParams);
    await runReprocess(nextOrigParams, {
      jobId: originalJobId,
      isAi: false,
    });
  }, [capturedImage, originalJobId, params, runReprocess]);

  const handleRetake = useCallback(() => {
    requestSeqRef.current += 1;
    setProcessing(false);
    setAiExtracting(false);
    setRoute('home');
    setCapturedImage(null);
    setStencil(null);
    setOriginalJobId(null);
    setAiJobId(null);
    setError(null);
  }, []);

  const handleSelectTier = useCallback(
    async (tier: PlanTier) => {
      if (tier !== 'demo' && !user) {
        const tierLabel = tier === 'pro' ? 'Pro' : 'Plus';
        setPendingTier(tier);
        openAuth({
          mode: 'register',
          reason: `Crie uma conta ou entre para ativar o plano ${tierLabel}.`,
          returnTo: 'paywall',
        });
        return;
      }

      setSubscribing(true);
      setPaywallError(null);
      setRestoreMessage(null);
      try {
        const result = await purchasePlan(tier, plan.billingMode, user?.id);
        if (result.status === 'cancelled') {
          return;
        }
        setPlan(result.plan);
        const dest = previousRoute;
        setRoute(dest);
        setPaywallReason(null);
        if (dest === 'preview' && capturedImage && stencil) {
          void runReprocess(params);
        }
      } catch (err: unknown) {
        if (err instanceof StencilApiError && err.status === 401) {
          setPendingTier(tier);
          openAuth({
            mode: 'login',
            reason: 'Sua sessão expirou. Entre novamente para ativar o plano.',
            returnTo: 'paywall',
          });
          return;
        }
        setPaywallError(
          err instanceof StencilApiError
            ? err.message
            : 'Não foi possível atualizar a assinatura.'
        );
      } finally {
        setSubscribing(false);
      }
    },
    [
      user,
      plan.billingMode,
      openAuth,
      previousRoute,
      capturedImage,
      stencil,
      params,
      runReprocess,
    ]
  );

  const completeAuth = useCallback(
    async (
      authCall: Promise<{ token: string; user: AuthUser; plan: PlanStatus }>
    ) => {
      setAuthLoading(true);
      setAuthError(null);
      try {
        const { token, user: nextUser, plan: nextPlan } = await authCall;
        setAuthToken(token);
        await saveAuthSession({ token, user: nextUser });
        setUser(nextUser);
        await initBilling(nextUser.id);

        let resolvedPlan = nextPlan;
        const requestedTier = pendingTier;
        setPendingTier(null);
        setAuthReason(null);

        if (requestedTier && requestedTier !== 'demo') {
          const result = await purchasePlan(
            requestedTier,
            resolvedPlan.billingMode,
            nextUser.id
          );
          if (result.status === 'cancelled') {
            setPlan(resolvedPlan);
            setRoute('paywall');
            return;
          }
          resolvedPlan = result.plan;
          setPlan(resolvedPlan);
          const dest = previousRoute;
          setPaywallReason(null);
          setRoute(dest);
          if (dest === 'preview' && capturedImage && stencil) {
            void runReprocess(params);
          }
          return;
        }

        setPlan(resolvedPlan);
        setRoute(authReturnRoute);
        if (
          authReturnRoute === 'preview' &&
          !resolvedPlan.entitlements.watermark &&
          capturedImage &&
          stencil
        ) {
          void runReprocess(params);
        }
      } catch (err: unknown) {
        setAuthError(
          err instanceof StencilApiError
            ? err.message
            : 'Não foi possível autenticar. Tente novamente.'
        );
      } finally {
        setAuthLoading(false);
      }
    },
    [
      pendingTier,
      previousRoute,
      authReturnRoute,
      capturedImage,
      stencil,
      params,
      runReprocess,
    ]
  );

  const handleRestorePurchases = useCallback(async () => {
    if (!user) {
      openAuth({
        mode: 'login',
        reason: 'Entre na sua conta para restaurar compras anteriores.',
        returnTo: 'paywall',
      });
      return;
    }
    setRestoring(true);
    setPaywallError(null);
    setRestoreMessage(null);
    try {
      const restored = await restorePurchases(user.id);
      setPlan(restored);
      if (restored.tier !== 'demo') {
        setRestoreMessage(
          `Assinatura ${restored.entitlements.label} restaurada com sucesso.`
        );
        if (previousRoute === 'preview' && capturedImage && stencil) {
          void runReprocess(params);
        }
      } else {
        setRestoreMessage(
          'Nenhuma assinatura ativa encontrada para esta conta.'
        );
      }
    } catch (err: unknown) {
      setPaywallError(
        err instanceof StencilApiError
          ? err.message
          : 'Não foi possível restaurar suas compras.'
      );
    } finally {
      setRestoring(false);
    }
  }, [
    user,
    openAuth,
    previousRoute,
    capturedImage,
    stencil,
    params,
    runReprocess,
  ]);

  const handleLogout = useCallback(async () => {
    await logoutAccount();
    setAuthToken(null);
    setUser(null);
    setPendingTier(null);
    setRestoreMessage(null);
    await logoutBilling();
    await saveAuthSession(null);
    const demoPlan = await fetchPlan();
    setPlan(demoPlan);
    if (previousRoute === 'preview' && capturedImage && stencil) {
      void runReprocess(params);
    }
  }, [previousRoute, capturedImage, stencil, params, runReprocess]);

  if (!fontsLoaded) {
    return (
      <View className="flex-1 items-center justify-center bg-[#070607]">
        <ActivityIndicator size="large" color="#ea580c" />
      </View>
    );
  }

  return (
    <SafeAreaProvider>
      <StatusBar style="light" />
      {showSplash ? (
        <SplashScreen onFinish={() => setShowSplash(false)} />
      ) : route === 'auth' ? (
        <AuthScreen
          initialMode={authInitialMode}
          loading={authLoading}
          error={authError}
          reason={authReason}
          onLogin={(input) => {
            void completeAuth(loginAccount(input));
          }}
          onRegister={(input) => {
            void completeAuth(registerAccount(input));
          }}
          onClose={() => {
            setPendingTier(null);
            setAuthReason(null);
            setAuthError(null);
            setRoute(authReturnRoute);
          }}
        />
      ) : route === 'paywall' ? (
        <PaywallScreen
          plan={plan}
          user={user}
          loading={subscribing}
          restoring={restoring}
          error={paywallError}
          restoreMessage={restoreMessage}
          reason={paywallReason}
          onOpenAuth={() => openAuth({ mode: 'login', returnTo: 'paywall' })}
          onLogout={() => {
            void handleLogout();
          }}
          onRestorePurchases={() => {
            void handleRestorePurchases();
          }}
          onSelectTier={(tier) => {
            void handleSelectTier(tier);
          }}
          onClose={() => {
            setPaywallReason(null);
            setRestoreMessage(null);
            setRoute(previousRoute);
          }}
        />
      ) : route === 'home' ? (
        <HomeScreen
          planTier={plan.tier}
          user={user}
          onOpenAuth={() => openAuth({ mode: 'login', returnTo: 'home' })}
          onOpenPaywall={() => openPaywall()}
          onImageCaptured={handleImageCaptured}
        />
      ) : route === 'preview' ? (
        <PreviewScreen
          stencil={stencil}
          params={params}
          loading={processing}
          aiExtracting={aiExtracting}
          hasAiCache={Boolean(aiJobId)}
          planTier={plan.tier}
          error={error}
          onChangeParams={handleChangeParams}
          onCommitThreshold={handleCommitThreshold}
          onExtractAI={() => {
            void handleExtractAI();
          }}
          onUseOriginal={() => {
            void handleUseOriginal();
          }}
          onOpenPaywall={openPaywall}
          onRetake={handleRetake}
          onPrint={() => setRoute('print')}
        />
      ) : stencil ? (
        <PrintScreen
          stencil={stencil}
          scalePct={params.scalePct}
          onBackToPreview={() => setRoute('preview')}
          onDone={handleRetake}
        />
      ) : (
        <HomeScreen
          planTier={plan.tier}
          user={user}
          onOpenAuth={() => openAuth({ mode: 'login', returnTo: 'home' })}
          onOpenPaywall={() => openPaywall()}
          onImageCaptured={handleImageCaptured}
        />
      )}
    </SafeAreaProvider>
  );
}
