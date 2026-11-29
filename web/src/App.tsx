import {
  Suspense,
  lazy,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react';
import { Toaster } from 'sonner';
import { HomeCapture } from '@/features/capture/HomeCapture';
import { useLegalRoutes } from '@/hooks/useLegalRoutes';
import {
  StudioWorkflowActions,
  useSessionAndBilling,
} from '@/hooks/useSessionAndBilling';
import { useStencilWorkflow } from '@/hooks/useStencilWorkflow';
import { STUDIO_DEMO_SAMPLES } from '@/lib/demoSamples';
import { loginAccount, registerAccount } from '@/lib/stencilApi';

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

export function App() {
  const [sacMounted, setSacMounted] = useState(false);
  const [sacOpen, setSacOpen] = useState(false);
  const [installEvent, setInstallEvent] =
    useState<BeforeInstallPromptEvent | null>(null);

  const studioActionsRef = useRef<StudioWorkflowActions>({
    reprocessIfActive: () => {},
    retakeIfStudio: () => {},
  });

  const legal = useLegalRoutes();
  const session = useSessionAndBilling({ studioActionsRef });
  const preloadStudio = useCallback(() => {
    void loadStencilStudio();
  }, []);

  const workflow = useStencilWorkflow({
    user: session.user,
    onOpenAuth: session.openAuth,
    onSessionExpired: session.handleSessionExpired,
    onOpenPaywall: session.openPaywall,
    onPlanUpdated: session.setPlan,
    onPreloadStudio: preloadStudio,
  });

  useEffect(() => {
    studioActionsRef.current = {
      reprocessIfActive: workflow.reprocessIfActive,
      retakeIfStudio: workflow.retakeIfStudio,
    };
  }, [workflow.reprocessIfActive, workflow.retakeIfStudio]);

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

  const openSac = useCallback(() => {
    setSacMounted(true);
    setSacOpen(true);
  }, []);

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

      {workflow.route === 'studio' && workflow.captured ? (
        <Suspense
          fallback={
            <div className="flex h-[100dvh] items-center justify-center bg-[#070607] text-xs font-medium text-stone-400">
              Abrindo estúdio…
            </div>
          }
        >
          <StencilStudio
            originalUrl={workflow.captured.previewUrl}
            stencil={workflow.stencil}
            params={workflow.params}
            loading={workflow.processing}
            aiExtracting={workflow.aiExtracting}
            aiTask={workflow.aiTask}
            hasAiCache={Boolean(workflow.aiJobId)}
            hasBgCache={Boolean(workflow.bgJobId)}
            planTier={session.plan.tier}
            plan={session.plan}
            user={session.user}
            error={workflow.studioError}
            onChangeParams={workflow.handleChangeParams}
            onCommitThreshold={workflow.handleCommitThreshold}
            onExtractAI={() => void workflow.runAIOperation('extract')}
            onRemoveBgAI={() => void workflow.runAIOperation('remove_bg')}
            onUseOriginal={() => void workflow.handleUseOriginal()}
            onOpenPaywall={session.openPaywall}
            onOpenAuth={() => session.openAuth('login')}
            onOpenSac={openSac}
            onOpenCrop={
              workflow.cropStageImage ? workflow.handleOpenCrop : undefined
            }
            onRetake={workflow.handleRetake}
          />
        </Suspense>
      ) : (
        <HomeCapture
          planTier={session.plan.tier}
          user={session.user}
          capturing={workflow.capturing}
          error={workflow.captureError}
          canInstallPwa={Boolean(installEvent)}
          onInstallPwa={() => {
            if (!installEvent) return;
            void installEvent.prompt().then(() => setInstallEvent(null));
          }}
          onOpenAuth={() => session.openAuth('login')}
          onOpenPaywall={() => session.openPaywall()}
          onOpenSac={openSac}
          onOpenLegal={legal.openLegal}
          onSelectFile={(f) => void workflow.handleSelectFile(f)}
          onSelectSample={(sample) => void workflow.handleSelectSample(sample)}
        />
      )}

      {session.authMounted ? (
        <Suspense fallback={null}>
          <AuthDrawer
            open={session.authOpen}
            onOpenChange={session.setAuthOpen}
            initialMode={session.authMode}
            reason={session.authReason}
            notice={session.authNotice}
            resetToken={session.resetToken}
            loading={session.authLoading}
            error={session.authError}
            user={session.user}
            plan={session.plan}
            onLogin={(input) => void session.completeAuth(loginAccount(input))}
            onRegister={(input) =>
              void session.completeAuth(registerAccount(input))
            }
            onRequestReset={(em) => void session.handleRequestReset(em)}
            onConfirmReset={(input) => void session.handleConfirmReset(input)}
            onOpenLegal={legal.openLegal}
            onLogout={() => void session.handleLogout()}
            onSyncBilling={() => void session.handleSyncBilling()}
            onDeleteAccount={() => void session.handleDeleteAccount()}
          />
        </Suspense>
      ) : null}

      {session.paywallMounted ? (
        <Suspense fallback={null}>
          <PaywallDrawer
            open={session.paywallOpen}
            onOpenChange={session.setPaywallOpen}
            plan={session.plan}
            user={session.user}
            reason={session.paywallReason}
            loading={session.subscribing}
            restoring={session.syncingBilling}
            onSelectTier={(t) => void session.handleSelectTier(t)}
            onSyncBilling={() => void session.handleSyncBilling()}
            onOpenAuth={() => {
              session.setPaywallOpen(false);
              session.openAuth('login');
            }}
            onOpenLegal={legal.openLegal}
            onTrySample={
              workflow.route === 'home'
                ? () => {
                    session.setPaywallOpen(false);
                    void workflow.handleSelectSample(STUDIO_DEMO_SAMPLES[0]);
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
            user={session.user}
            plan={session.plan}
            syncing={session.syncingBilling}
            onSyncBilling={() => void session.handleSyncBilling()}
            onOpenAuth={() => {
              setSacOpen(false);
              session.openAuth('login');
            }}
            onOpenLegal={legal.openLegal}
          />
        </Suspense>
      ) : null}

      {legal.legalMounted ? (
        <Suspense fallback={null}>
          <LegalDrawer
            open={legal.legalOpen}
            onOpenChange={legal.handleLegalOpenChange}
            doc={legal.legalDoc}
            onChangeDoc={legal.setLegalDoc}
            onOpenAccount={() => session.openAuth('login')}
          />
        </Suspense>
      ) : null}

      {workflow.cropModalMounted && workflow.cropStageImage ? (
        <Suspense fallback={null}>
          <ImageCropModal
            open={workflow.cropModalOpen}
            imageUrl={workflow.cropStageImage.previewUrl}
            imageWidth={workflow.cropStageImage.width}
            imageHeight={workflow.cropStageImage.height}
            submitting={workflow.cropSubmitting}
            onCancel={workflow.handleCancelCrop}
            onUseFull={() => void workflow.handleUseFullFromCrop()}
            onConfirmCrop={(crop, rot) =>
              void workflow.handleConfirmCrop(crop, rot)
            }
          />
        </Suspense>
      ) : null}
    </>
  );
}

export default App;
