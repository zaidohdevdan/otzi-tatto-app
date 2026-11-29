import { useCallback, useRef, useState } from 'react';
import { toast } from 'sonner';
import type { AuthMode } from '@/features/auth/AuthDrawer';
import { cropAndRotateImageFile, prepareCapturedFile } from '@/lib/capture';
import { buildSampleFile, StudioDemoSample } from '@/lib/demoSamples';
import {
  extractTattooWithAI,
  fetchPlan,
  generateStencil,
  removeBackgroundWithAI,
  reprocessStencil,
  StencilApiError,
} from '@/lib/stencilApi';
import {
  AppRoute,
  AuthUser,
  CapturedImage,
  CropRect,
  PlanStatus,
  RotateDeg,
  StencilParams,
  StencilResult,
} from '@/lib/types';

export const DEFAULT_STENCIL_PARAMS: StencilParams = {
  threshold: 0,
  invert: false,
  mode: 'original',
  rotateDeg: 0,
  removeBg: false,
  scalePct: 100,
  strokeWidth: 0,
  crop: null,
  mirror: false,
  eraseStrokes: [],
};

interface UseStencilWorkflowOptions {
  user: AuthUser | null;
  onOpenAuth: (mode?: AuthMode, reason?: string) => void;
  onSessionExpired: () => void;
  onOpenPaywall: (reason?: string) => void;
  onPlanUpdated: (nextPlan: PlanStatus) => void;
  onPreloadStudio: () => void;
}

export function useStencilWorkflow({
  user,
  onOpenAuth,
  onSessionExpired,
  onOpenPaywall,
  onPlanUpdated,
  onPreloadStudio,
}: UseStencilWorkflowOptions) {
  const [route, setRoute] = useState<AppRoute>('home');
  const [sourceImage, setSourceImage] = useState<CapturedImage | null>(null);
  const [cropModalMounted, setCropModalMounted] = useState(false);
  const [cropModalOpen, setCropModalOpen] = useState(false);
  const [cropSubmitting, setCropSubmitting] = useState(false);
  const [captured, setCaptured] = useState<CapturedImage | null>(null);
  const [capturing, setCapturing] = useState(false);
  const [captureError, setCaptureError] = useState<string | null>(null);

  const [params, setParams] = useState<StencilParams>(DEFAULT_STENCIL_PARAMS);
  const [stencil, setStencil] = useState<StencilResult | null>(null);
  const [originalJobId, setOriginalJobId] = useState<string | null>(null);
  const [aiJobId, setAiJobId] = useState<string | null>(null);
  const [bgJobId, setBgJobId] = useState<string | null>(null);
  const [processing, setProcessing] = useState(false);
  const [aiExtracting, setAiExtracting] = useState(false);
  const [aiTask, setAiTask] = useState<'extract' | 'remove_bg' | null>(null);
  const [studioError, setStudioError] = useState<string | null>(null);

  const reqSeqRef = useRef(0);
  const activeStencilUrlRef = useRef<string | null>(null);
  const aiInFlightRef = useRef(false);
  const aiMetaRef = useRef<{
    provider?: string;
    fallback?: boolean;
    hd?: boolean;
  } | null>(null);
  const bgMetaRef = useRef<{
    provider?: string;
    fallback?: boolean;
    hd?: boolean;
  } | null>(null);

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
        aiMetaRef.current = null;
        bgMetaRef.current = null;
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
        hdExtracted?: boolean;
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
      const targetHasAiMeta = targetIsAi || targetBgRemoved;
      const targetProvider = overrideTarget?.aiProvider ?? stencil.aiProvider;
      const targetFallback =
        overrideTarget?.aiFallback ?? Boolean(stencil.aiFallback);
      const targetHd =
        overrideTarget?.hdExtracted ?? Boolean(stencil.hdExtracted);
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
          ...(targetHasAiMeta &&
          (res.hdExtracted === undefined ? targetHd : res.hdExtracted)
            ? { hdExtracted: true }
            : {}),
          ...(targetHasAiMeta && targetProvider
            ? { aiProvider: targetProvider }
            : {}),
          ...(targetHasAiMeta && targetFallback ? { aiFallback: true } : {}),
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
      initialMode: StencilParams['mode'] = DEFAULT_STENCIL_PARAMS.mode
    ) => {
      setCapturing(true);
      setCaptureError(null);
      onPreloadStudio();
      const nextParams: StencilParams = {
        ...DEFAULT_STENCIL_PARAMS,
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
    [
      captured?.previewUrl,
      sourceImage?.previewUrl,
      onPreloadStudio,
      runInitial,
      setStencilSafe,
    ]
  );

  const handleSelectFile = useCallback(
    async (file: File) => {
      setCapturing(true);
      setCaptureError(null);
      onPreloadStudio();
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
    [sourceImage?.previewUrl, captured?.previewUrl, onPreloadStudio]
  );

  const handleSelectSample = useCallback(
    async (sample: StudioDemoSample) => {
      setCapturing(true);
      setCaptureError(null);
      onPreloadStudio();
      try {
        const file = await buildSampleFile(sample.id);
        if (
          sourceImage?.previewUrl &&
          sourceImage.previewUrl !== captured?.previewUrl
        ) {
          URL.revokeObjectURL(sourceImage.previewUrl);
        }
        setSourceImage(null);
        await commitCapturedFile(file, 'original');
      } catch {
        setCapturing(false);
        toast.error('Não foi possível abrir o exemplo no estúdio.');
      }
    },
    [
      commitCapturedFile,
      sourceImage?.previewUrl,
      captured?.previewUrl,
      onPreloadStudio,
    ]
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
      route === 'studio' ? params.mode : DEFAULT_STENCIL_PARAMS.mode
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
          route === 'studio' ? params.mode : DEFAULT_STENCIL_PARAMS.mode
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

  const runAIOperation = useCallback(
    async (kind: 'extract' | 'remove_bg') => {
      if (!captured || !stencil || aiInFlightRef.current) return;
      if (!user) {
        onOpenAuth(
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
        const meta =
          kind === 'remove_bg' ? bgMetaRef.current : aiMetaRef.current;
        setParams(nextAiParams);
        await runReprocess(nextAiParams, {
          jobId: cachedJobId,
          isAi: kind === 'extract',
          bgRemoved: kind === 'remove_bg',
          aiProvider: meta?.provider,
          aiFallback: meta?.fallback,
          hdExtracted: meta?.hd,
        });
        return;
      }

      const sourceJobId = originalJobId ?? stencil.jobId;
      const seq = ++reqSeqRef.current;
      aiInFlightRef.current = true;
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
          bgMetaRef.current = {
            provider: res.aiProvider,
            fallback: res.aiFallback,
            hd: res.hdExtracted,
          };
          if (res.aiFallback) {
            toast.warning(
              'IA generativa no limite de cota — remoção de fundo local aplicada.'
            );
          } else {
            toast.success('Fundo removido com IA.');
          }
          setParams(nextAiParams);
          setStencilSafe({
            ...res,
            aiExtracted: false,
            bgRemoved: true,
          });
        } else {
          setAiJobId(res.jobId);
          aiMetaRef.current = {
            provider: res.aiProvider,
            fallback: res.aiFallback,
            hd: res.hdExtracted,
          };
          if (res.aiFallback) {
            toast.warning(
              'IA generativa no limite de cota — isolamento semântico local aplicado.'
            );
          } else {
            toast.success('Arte isolada da pele com sucesso.');
          }
          setParams(nextAiParams);
          setStencilSafe({
            ...res,
            aiExtracted: true,
            bgRemoved: false,
          });
        }
        void fetchPlan().then(onPlanUpdated);
      } catch (err: unknown) {
        if (seq !== reqSeqRef.current) return;
        if (err instanceof StencilApiError && err.status === 401) {
          onSessionExpired();
          return;
        }
        if (err instanceof StencilApiError && err.status === 402) {
          onOpenPaywall(err.message);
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
        aiInFlightRef.current = false;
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
      onOpenAuth,
      onSessionExpired,
      onOpenPaywall,
      onPlanUpdated,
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
    aiMetaRef.current = null;
    bgMetaRef.current = null;
    setStudioError(null);
    setRoute('home');
  }, [captured?.previewUrl, sourceImage?.previewUrl, setStencilSafe]);

  const reprocessIfActive = useCallback(() => {
    if (route === 'studio' && captured && stencil) {
      void runReprocess(params);
    }
  }, [route, captured, stencil, params, runReprocess]);

  const retakeIfStudio = useCallback(() => {
    if (route === 'studio') {
      handleRetake();
    }
  }, [route, handleRetake]);

  return {
    route,
    captured,
    capturing,
    captureError,
    params,
    stencil,
    aiJobId,
    bgJobId,
    processing,
    aiExtracting,
    aiTask,
    studioError,
    cropStageImage,
    cropModalMounted,
    cropModalOpen,
    cropSubmitting,
    handleSelectFile,
    handleSelectSample,
    handleOpenCrop,
    handleCancelCrop,
    handleUseFullFromCrop,
    handleConfirmCrop,
    handleChangeParams,
    handleCommitThreshold,
    runAIOperation,
    handleUseOriginal,
    handleRetake,
    reprocessIfActive,
    retakeIfStudio,
  };
}
