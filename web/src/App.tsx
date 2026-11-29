import {
  Suspense,
  lazy,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react';
import { Toaster, toast } from 'sonner';
import type { AuthMode } from '@/features/auth/AuthDrawer';
import type { LegalDoc } from '@/features/legal/LegalDrawer';
import { HomeCapture } from '@/features/capture/HomeCapture';
import { cropAndRotateImageFile, prepareCapturedFile } from '@/lib/capture';
import {
  buildSampleFile,
  STUDIO_DEMO_SAMPLES,
  StudioDemoSample,
} from '@/lib/demoSamples';
import {
  DEFAULT_DEMO_PLAN,
  confirmPasswordReset,
  createBillingCheckout,
  deleteAccount,
  extractTattooWithAI,
  fetchMe,
  fetchPlan,
  generateStencil,
  loginAccount,
  logoutAccount,
  registerAccount,
  removeBackgroundWithAI,
  reprocessStencil,
  requestPasswordReset,
  StencilApiError,
  subscribePlan,
  syncBilling,
} from '@/lib/stencilApi';
import {
  AppRoute,
  AuthUser,
  CapturedImage,
  CropRect,
  PlanStatus,
  PlanTier,
  RotateDeg,
  StencilParams,
  StencilResult,
} from '@/lib/types';

const loadStencilStudio = () => import('@/features/studio/StencilStudio');
const StencilStudio = lazy(() =>
  loadStencilStudio().then((m) => ({ default: m.StencilStudio }))
);
const ImageCropModal = lazy(() =>
  import('@/features/capture/ImageCropModal').then((m) => ({
    default: m.ImageCropModal,
  }))
);
const AuthDrawer = lazy(() =>
  import('@/features/auth/AuthDrawer').then((m) => ({
    default: m.AuthDrawer,
  }))
);
const PaywallDrawer = lazy(() =>
  import('@/features/paywall/PaywallDrawer').then((m) => ({
    default: m.PaywallDrawer,
  }))
);
const SacDrawer = lazy(() =>
  import('@/features/sac/SacDrawer').then((m) => ({
    default: m.SacDrawer,
  }))
);
const LegalDrawer = lazy(() =>
  import('@/features/legal/LegalDrawer').then((m) => ({
    default: m.LegalDrawer,
  }))
);

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>;
}

const DEFAULT_PARAMS: StencilParams = {
  threshold: 0,
  invert: false,
  mode: 'studio_line',
  rotateDeg: 0,
  removeBg: false,
  scalePct: 100,
  strokeWidth: 0,
  crop: null,
  mirror: false,
  eraseStrokes: [],
};

export function App() {
  const [route, setRoute] = useState<AppRoute>('home');
  const [sourceImage, setSourceImage] = useState<CapturedImage | null>(null);
  const [cropModalMounted, setCropModalMounted] = useState(false);
  const [cropModalOpen, setCropModalOpen] = useState(false);
  const [cropSubmitting, setCropSubmitting] = useState(false);
  const [captured, setCaptured] = useState<CapturedImage | null>(null);
  const [capturing, setCapturing] = useState(false);
  const [captureError, setCaptureError] = useState<string | null>(null);

  const [params, setParams] = useState<StencilParams>(DEFAULT_PARAMS);
  const [stencil, setStencil] = useState<StencilResult | null>(null);
  const [originalJobId, setOriginalJobId] = useState<string | null>(null);
  const [aiJobId, setAiJobId] = useState<string | null>(null);
  const [bgJobId, setBgJobId] = useState<string | null>(null);
  const [processing, setProcessing] = useState(false);
  const [aiExtracting, setAiExtracting] = useState(false);
  const [aiTask, setAiTask] = useState<'extract' | 'remove_bg' | null>(null);
  const [studioError, setStudioError] = useState<string | null>(null);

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

  const [sacMounted, setSacMounted] = useState(false);
  const [sacOpen, setSacOpen] = useState(false);

  const [legalMounted, setLegalMounted] = useState(false);
  const [legalOpen, setLegalOpen] = useState(false);
  const [legalDoc, setLegalDoc] = useState<LegalDoc>('privacy');
  const [syncingBilling, setSyncingBilling] = useState(false);
  const [installEvent, setInstallEvent] =
    useState<BeforeInstallPromptEvent | null>(null);

  const reqSeqRef = useRef(0);
  const activeStencilUrlRef = useRef<string | null>(null);

  // Hydrate authenticated HttpOnly cookie session + plan status on boot,
  // and reconcile returns from Mercado Pago Checkout Pro (?payment=success|pending|failure).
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

    const syncLegalFromPath = () => {
      const path = window.location.pathname.toLowerCase();
      if (path === '/privacidade') {
        setLegalDoc('privacy');
        setLegalMounted(true);
        setLegalOpen(true);
      } else if (path === '/termos') {
        setLegalDoc('terms');
        setLegalMounted(true);
        setLegalOpen(true);
      }
    };
    syncLegalFromPath();
    window.addEventListener('popstate', syncLegalFromPath);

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
      window.removeEventListener('popstate', syncLegalFromPath);
    };
  }, []);

  // Capture PWA install availability for standalone install pill.
  useEffect(() => {
    const onBeforeInstall = (e: Event) => {
      e.preventDefault();
      setInstallEvent(e as BeforeInstallPromptEvent);
    };
    window.addEventListener('beforeinstallprompt', onBeforeInstall);
    return () =>
      window.removeEventListener('beforeinstallprompt', onBeforeInstall);
  }, []);

  // Revoke previous stencil ObjectURLs cleanly to prevent memory leaks.
  const setStencilSafe = useCallback((next: StencilResult | null) => {
    if (
      activeStencilUrlRef.current &&
      activeStencilUrlRef.current !== next?.previewUrl
    ) {
      URL.revokeObjectURL(activeStencilUrlRef.current);
    }
    activeStencilUrlRef.current = next?.previewUrl ?? null;
    setStencil(next);
  }, []);

  const runInitial = useCallback(
    async (img: CapturedImage, nextParams: StencilParams) => {
      const seq = ++reqSeqRef.current;
      setProcessing(true);
      setAiExtracting(false);
      setStudioError(null);
      try {
        const res = await generateStencil(img, nextParams);
        if (seq !== reqSeqRef.current) {
          URL.revokeObjectURL(res.previewUrl);
          return;
        }
        setOriginalJobId(res.jobId);
        setAiJobId(null);
        setBgJobId(null);
        setStencilSafe(res);
      } catch (err: unknown) {
        if (seq !== reqSeqRef.current) return;
        setStudioError(
          err instanceof StencilApiError
            ? err.message
            : 'Erro ao preparar o decalque.'
        );
      } finally {
        if (seq === reqSeqRef.current) setProcessing(false);
      }
    },
    [setStencilSafe]
  );

  const runReprocess = useCallback(
    async (
      nextParams: StencilParams,
      overrideTarget?: {
        jobId: string;
        isAi: boolean;
        bgRemoved?: boolean;
        aiProvider?: string;
        aiFallback?: boolean;
      }
    ) => {
      if (!captured) return;
      if (!stencil) {
        await runInitial(captured, nextParams);
        return;
      }

      const targetJobId = overrideTarget?.jobId ?? stencil.jobId;
      const targetIsAi = overrideTarget?.isAi ?? Boolean(stencil.aiExtracted);
      const targetBgRemoved =
        overrideTarget?.bgRemoved ?? Boolean(stencil.bgRemoved);
      const targetProvider = overrideTarget?.aiProvider ?? stencil.aiProvider;
      const targetFallback =
        overrideTarget?.aiFallback ?? Boolean(stencil.aiFallback);
      const seq = ++reqSeqRef.current;
      setProcessing(true);
      setAiExtracting(false);
      setAiTask(null);
      setStudioError(null);

      try {
        const res = await reprocessStencil(targetJobId, captured, nextParams);
        if (seq !== reqSeqRef.current) {
          URL.revokeObjectURL(res.previewUrl);
          return;
        }
        setStencilSafe({
          ...res,
          aiExtracted: targetIsAi,
          ...(targetBgRemoved ? { bgRemoved: true } : {}),
          ...(targetIsAi && res.hdExtracted === undefined && stencil.hdExtracted
            ? { hdExtracted: true }
            : {}),
          ...(targetIsAi && targetProvider
            ? { aiProvider: targetProvider }
            : {}),
          ...(targetIsAi && targetFallback ? { aiFallback: true } : {}),
        });
      } catch (err: unknown) {
        if (seq !== reqSeqRef.current) return;
        setStudioError(
          err instanceof StencilApiError
            ? err.message
            : 'Erro ao atualizar o decalque.'
        );
      } finally {
        if (seq === reqSeqRef.current) setProcessing(false);
      }
    },
    [captured, stencil, runInitial, setStencilSafe]
  );

  const commitCapturedFile = useCallback(
    async (
      file: File,
      initialMode: StencilParams['mode'] = DEFAULT_PARAMS.mode
    ) => {
      setCapturing(true);
      setCaptureError(null);
      void loadStencilStudio();
      const nextParams: StencilParams = {
        ...DEFAULT_PARAMS,
        mode: initialMode,
      };
      try {
        const nextImg = await prepareCapturedFile(file);
        if (
          captured?.previewUrl &&
          captured.previewUrl !== sourceImage?.previewUrl
        ) {
          URL.revokeObjectURL(captured.previewUrl);
        }
        setCaptured(nextImg);
        setParams(nextParams);
        setStencilSafe(null);
        setOriginalJobId(null);
        setAiJobId(null);
        setBgJobId(null);
        setRoute('studio');
        void runInitial(nextImg, nextParams);
      } catch (err: unknown) {
        const msg =
          err instanceof StencilApiError
            ? err.message
            : 'Não foi possível carregar essa imagem.';
        setCaptureError(msg);
        toast.error(msg);
      } finally {
        setCapturing(false);
      }
    },
    [captured?.previewUrl, sourceImage?.previewUrl, runInitial, setStencilSafe]
  );

  const handleSelectFile = useCallback(
    async (file: File) => {
      setCapturing(true);
      setCaptureError(null);
      void loadStencilStudio();
      try {
        const prepared = await prepareCapturedFile(file);
        if (
          sourceImage?.previewUrl &&
          sourceImage.previewUrl !== captured?.previewUrl
        ) {
          URL.revokeObjectURL(sourceImage.previewUrl);
        }
        setSourceImage(prepared);
        setCropModalMounted(true);
        setCropModalOpen(true);
      } catch (err: unknown) {
        const msg =
          err instanceof StencilApiError
            ? err.message
            : 'Não foi possível carregar essa imagem.';
        setCaptureError(msg);
        toast.error(msg);
      } finally {
        setCapturing(false);
      }
    },
    [sourceImage?.previewUrl, captured?.previewUrl]
  );

  const handleSelectSample = useCallback(
    async (sample: StudioDemoSample) => {
      setCapturing(true);
      setCaptureError(null);
      void loadStencilStudio();
      try {
        const file = await buildSampleFile(sample.id);
        if (
          sourceImage?.previewUrl &&
          sourceImage.previewUrl !== captured?.previewUrl
        ) {
          URL.revokeObjectURL(sourceImage.previewUrl);
        }
        setSourceImage(null);
        await commitCapturedFile(file, sample.recommendedMode);
      } catch {
        setCapturing(false);
        toast.error('Não foi possível abrir o exemplo no estúdio.');
      }
    },
    [commitCapturedFile, sourceImage?.previewUrl, captured?.previewUrl]
  );

  const cropStageImage = sourceImage ?? captured;

  const handleOpenCrop = useCallback(() => {
    if (!cropStageImage) return;
    setCropModalMounted(true);
    setCropModalOpen(true);
  }, [cropStageImage]);

  const handleCancelCrop = useCallback(() => {
    setCropModalOpen(false);
    if (
      route === 'home' &&
      sourceImage?.previewUrl &&
      sourceImage.previewUrl !== captured?.previewUrl
    ) {
      URL.revokeObjectURL(sourceImage.previewUrl);
      setSourceImage(null);
    }
  }, [route, sourceImage?.previewUrl, captured?.previewUrl]);

  const handleUseFullFromCrop = useCallback(async () => {
    if (!cropStageImage) return;
    setCropModalOpen(false);
    await commitCapturedFile(
      cropStageImage.file,
      route === 'studio' ? params.mode : DEFAULT_PARAMS.mode
    );
  }, [cropStageImage, commitCapturedFile, route, params.mode]);

  const handleConfirmCrop = useCallback(
    async (crop: CropRect, rotateDeg: RotateDeg) => {
      if (!cropStageImage) return;
      setCropSubmitting(true);
      try {
        const croppedFile = await cropAndRotateImageFile(
          cropStageImage.file,
          crop,
          rotateDeg
        );
        setCropModalOpen(false);
        await commitCapturedFile(
          croppedFile,
          route === 'studio' ? params.mode : DEFAULT_PARAMS.mode
        );
      } catch (err: unknown) {
        toast.error(
          err instanceof StencilApiError
            ? err.message
            : 'Não foi possível recortar a imagem.'
        );
      } finally {
        setCropSubmitting(false);
      }
    },
    [cropStageImage, commitCapturedFile, route, params.mode]
  );

  const handleChangeParams = useCallback(
    (next: StencilParams) => {
      const geometryChanged =
        next.rotateDeg !== params.rotateDeg ||
        next.crop !== params.crop ||
        next.mirror !== params.mirror ||
        next.scalePct !== params.scalePct;

      if (
        !stencil?.aiExtracted &&
        (next.rotateDeg !== params.rotateDeg || next.crop !== params.crop)
      ) {
        if (aiJobId) setAiJobId(null);
        if (bgJobId) setBgJobId(null);
      }

      const resolved: StencilParams =
        geometryChanged && next.eraseStrokes.length > 0
          ? { ...next, eraseStrokes: [] }
          : next;

      setParams(resolved);
      void runReprocess(resolved);
    },
    [params, stencil?.aiExtracted, aiJobId, bgJobId, runReprocess]
  );

  const handleCommitThreshold = useCallback(
    (threshold: number) => {
      const next = { ...params, threshold };
      setParams(next);
      void runReprocess(next);
    },
    [params, runReprocess]
  );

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

  const openSac = useCallback(() => {
    setSacMounted(true);
    setSacOpen(true);
  }, []);

  const openLegal = useCallback((doc: LegalDoc) => {
    setLegalMounted(true);
    setLegalDoc(doc);
    setLegalOpen(true);
  }, []);

  const handleLegalOpenChange = useCallback((open: boolean) => {
    setLegalOpen(open);
    if (!open) {
      const path = window.location.pathname.toLowerCase();
      if (path === '/privacidade' || path === '/termos') {
        window.history.replaceState({}, '', '/');
      }
    }
  }, []);

  const runAIOperation = useCallback(
    async (kind: 'extract' | 'remove_bg') => {
      if (!captured || !stencil) return;
      if (!user) {
        openAuth(
          'register',
          kind === 'remove_bg'
            ? 'Crie uma conta gratuita ou entre para remover o fundo com IA.'
            : 'Crie uma conta gratuita ou entre para extrair a arte da pele com IA.'
        );
        return;
      }

      const nextAiParams: StencilParams = {
        ...params,
        removeBg: false,
        rotateDeg: 0,
        crop: null,
        eraseStrokes: [],
      };
      const cachedJobId = kind === 'remove_bg' ? bgJobId : aiJobId;
      if (cachedJobId) {
        setParams(nextAiParams);
        await runReprocess(nextAiParams, {
          jobId: cachedJobId,
          isAi: true,
          bgRemoved: kind === 'remove_bg',
          aiProvider: stencil.aiProvider,
          aiFallback: stencil.aiFallback,
        });
        return;
      }

      const sourceJobId = originalJobId ?? stencil.jobId;
      const seq = ++reqSeqRef.current;
      setProcessing(true);
      setAiExtracting(true);
      setAiTask(kind);
      setStudioError(null);

      try {
        const res =
          kind === 'remove_bg'
            ? await removeBackgroundWithAI(sourceJobId, captured, params)
            : await extractTattooWithAI(sourceJobId, captured, params);
        if (seq !== reqSeqRef.current) {
          URL.revokeObjectURL(res.previewUrl);
          return;
        }
        if (kind === 'remove_bg') {
          setBgJobId(res.jobId);
          if (res.aiFallback) {
            toast.warning(
              'IA generativa no limite de cota — remoção semântica local aplicada.'
            );
          } else {
            toast.success('Fundo removido com IA.');
          }
        } else {
          setAiJobId(res.jobId);
          if (res.aiFallback) {
            toast.warning(
              'IA generativa no limite de cota — isolamento semântico local aplicado.'
            );
          } else {
            toast.success('Arte isolada da pele com sucesso.');
          }
        }
        setParams(nextAiParams);
        setStencilSafe({
          ...res,
          aiExtracted: true,
          ...(kind === 'remove_bg' ? { bgRemoved: true } : {}),
        });
        void fetchPlan().then((updated) => setPlan(updated));
      } catch (err: unknown) {
        if (seq !== reqSeqRef.current) return;
        if (err instanceof StencilApiError && err.status === 401) {
          setUser(null);
          openAuth(
            'login',
            'Sua sessão expirou. Entre novamente para usar os recursos de IA.'
          );
          return;
        }
        if (err instanceof StencilApiError && err.status === 402) {
          openPaywall(err.message);
          return;
        }
        setStudioError(
          err instanceof StencilApiError
            ? err.message
            : kind === 'remove_bg'
              ? 'Erro ao remover o fundo com IA.'
              : 'Erro ao extrair o desenho com IA.'
        );
      } finally {
        if (seq === reqSeqRef.current) {
          setProcessing(false);
          setAiExtracting(false);
          setAiTask(null);
        }
      }
    },
    [
      captured,
      stencil,
      user,
      params,
      aiJobId,
      bgJobId,
      originalJobId,
      openAuth,
      openPaywall,
      runReprocess,
      setStencilSafe,
    ]
  );

  const handleUseOriginal = useCallback(async () => {
    if (!captured || !originalJobId) return;
    const nextOrig = { ...params, eraseStrokes: [] };
    setParams(nextOrig);
    await runReprocess(nextOrig, {
      jobId: originalJobId,
      isAi: false,
      bgRemoved: false,
    });
  }, [captured, originalJobId, params, runReprocess]);

  const handleRetake = useCallback(() => {
    reqSeqRef.current += 1;
    setProcessing(false);
    setAiExtracting(false);
    setAiTask(null);
    if (captured?.previewUrl) URL.revokeObjectURL(captured.previewUrl);
    if (
      sourceImage?.previewUrl &&
      sourceImage.previewUrl !== captured?.previewUrl
    ) {
      URL.revokeObjectURL(sourceImage.previewUrl);
    }
    setCaptured(null);
    setSourceImage(null);
    setCropModalOpen(false);
    setStencilSafe(null);
    setOriginalJobId(null);
    setAiJobId(null);
    setBgJobId(null);
    setStudioError(null);
    setRoute('home');
  }, [captured?.previewUrl, sourceImage?.previewUrl, setStencilSafe]);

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
          if (route === 'studio' && captured && stencil) {
            void runReprocess(params);
          }
          return;
        }

        if (
          route === 'studio' &&
          !res.plan.entitlements.watermark &&
          captured &&
          stencil
        ) {
          void runReprocess(params);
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
    [
      pendingTier,
      plan.billingMode,
      route,
      captured,
      stencil,
      params,
      runReprocess,
    ]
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
        if (route === 'studio' && captured && stencil) {
          void runReprocess(params);
        }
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
    [
      user,
      plan.billingMode,
      openAuth,
      route,
      captured,
      stencil,
      params,
      runReprocess,
    ]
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
      if (route === 'studio' && captured && stencil) {
        void runReprocess(params);
      }
    } catch (err: unknown) {
      toast.error(
        err instanceof StencilApiError
          ? err.message
          : 'Não foi possível verificar o pagamento.'
      );
    } finally {
      setSyncingBilling(false);
    }
  }, [route, captured, stencil, params, runReprocess]);

  const handleLogout = useCallback(async () => {
    await logoutAccount();
    setUser(null);
    setPendingTier(null);
    setPlan(DEFAULT_DEMO_PLAN);
    setAuthOpen(false);
    toast.message('Sessão encerrada com segurança.');
    if (route === 'studio') {
      handleRetake();
    }
  }, [route, handleRetake]);

  const handleDeleteAccount = useCallback(async () => {
    try {
      await deleteAccount();
      setUser(null);
      setPlan(DEFAULT_DEMO_PLAN);
      setAuthOpen(false);
      toast.success('Conta e dados excluídos permanentemente.');
      if (route === 'studio') {
        handleRetake();
      }
    } catch (err: unknown) {
      toast.error(
        err instanceof StencilApiError
          ? err.message
          : 'Não foi possível excluir a conta.'
      );
    }
  }, [route, handleRetake]);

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

  return (
    <>
      <Toaster
        theme="dark"
        position="top-center"
        richColors
        toastOptions={{
          style: {
            background: '#141217',
            border: '1px solid rgba(255,255,255,0.1)',
            color: '#faf7f2',
          },
        }}
      />

      {route === 'studio' && captured ? (
        <Suspense
          fallback={
            <div className="flex h-[100dvh] items-center justify-center bg-[#070607] text-xs font-medium text-stone-400">
              Abrindo estúdio…
            </div>
          }
        >
          <StencilStudio
            originalUrl={captured.previewUrl}
            stencil={stencil}
            params={params}
            loading={processing}
            aiExtracting={aiExtracting}
            aiTask={aiTask}
            hasAiCache={Boolean(aiJobId)}
            hasBgCache={Boolean(bgJobId)}
            planTier={plan.tier}
            plan={plan}
            user={user}
            error={studioError}
            onChangeParams={handleChangeParams}
            onCommitThreshold={handleCommitThreshold}
            onExtractAI={() => void runAIOperation('extract')}
            onRemoveBgAI={() => void runAIOperation('remove_bg')}
            onUseOriginal={() => void handleUseOriginal()}
            onOpenPaywall={openPaywall}
            onOpenAuth={() => openAuth('login')}
            onOpenSac={openSac}
            onOpenCrop={cropStageImage ? handleOpenCrop : undefined}
            onRetake={handleRetake}
          />
        </Suspense>
      ) : (
        <HomeCapture
          planTier={plan.tier}
          user={user}
          capturing={capturing}
          error={captureError}
          canInstallPwa={Boolean(installEvent)}
          onInstallPwa={() => {
            if (!installEvent) return;
            void installEvent.prompt().then(() => setInstallEvent(null));
          }}
          onOpenAuth={() => openAuth('login')}
          onOpenPaywall={() => openPaywall()}
          onOpenSac={openSac}
          onOpenLegal={openLegal}
          onSelectFile={(f) => void handleSelectFile(f)}
          onSelectSample={(sample) => void handleSelectSample(sample)}
        />
      )}

      {authMounted ? (
        <Suspense fallback={null}>
          <AuthDrawer
            open={authOpen}
            onOpenChange={setAuthOpen}
            initialMode={authMode}
            reason={authReason}
            notice={authNotice}
            resetToken={resetToken}
            loading={authLoading}
            error={authError}
            user={user}
            plan={plan}
            onLogin={(input) => void completeAuth(loginAccount(input))}
            onRegister={(input) => void completeAuth(registerAccount(input))}
            onRequestReset={(em) => void handleRequestReset(em)}
            onConfirmReset={(input) => void handleConfirmReset(input)}
            onOpenLegal={openLegal}
            onLogout={() => void handleLogout()}
            onSyncBilling={() => void handleSyncBilling()}
            onDeleteAccount={() => void handleDeleteAccount()}
          />
        </Suspense>
      ) : null}

      {paywallMounted ? (
        <Suspense fallback={null}>
          <PaywallDrawer
            open={paywallOpen}
            onOpenChange={setPaywallOpen}
            plan={plan}
            user={user}
            reason={paywallReason}
            loading={subscribing}
            restoring={syncingBilling}
            onSelectTier={(t) => void handleSelectTier(t)}
            onSyncBilling={() => void handleSyncBilling()}
            onOpenAuth={() => {
              setPaywallOpen(false);
              openAuth('login');
            }}
            onOpenLegal={openLegal}
            onTrySample={
              route === 'home'
                ? () => {
                    setPaywallOpen(false);
                    void handleSelectSample(STUDIO_DEMO_SAMPLES[0]);
                  }
                : undefined
            }
          />
        </Suspense>
      ) : null}

      {sacMounted ? (
        <Suspense fallback={null}>
          <SacDrawer
            open={sacOpen}
            onOpenChange={setSacOpen}
            user={user}
            plan={plan}
            syncing={syncingBilling}
            onSyncBilling={() => void handleSyncBilling()}
            onOpenAuth={() => {
              setSacOpen(false);
              openAuth('login');
            }}
            onOpenLegal={openLegal}
          />
        </Suspense>
      ) : null}

      {legalMounted ? (
        <Suspense fallback={null}>
          <LegalDrawer
            open={legalOpen}
            onOpenChange={handleLegalOpenChange}
            doc={legalDoc}
            onChangeDoc={setLegalDoc}
            onOpenAccount={() => openAuth('login')}
          />
        </Suspense>
      ) : null}

      {cropModalMounted && cropStageImage ? (
        <Suspense fallback={null}>
          <ImageCropModal
            open={cropModalOpen}
            imageUrl={cropStageImage.previewUrl}
            imageWidth={cropStageImage.width}
            imageHeight={cropStageImage.height}
            submitting={cropSubmitting}
            onCancel={handleCancelCrop}
            onUseFull={() => void handleUseFullFromCrop()}
            onConfirmCrop={(crop, rot) => void handleConfirmCrop(crop, rot)}
          />
        </Suspense>
      ) : null}
    </>
  );
}

export default App;
