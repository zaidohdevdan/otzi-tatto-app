import './global.css';
import React, { useCallback, useState } from 'react';
import { StatusBar } from 'expo-status-bar';
import { useFonts } from 'expo-font';
import { BebasNeue_400Regular } from '@expo-google-fonts/bebas-neue';
import {
  Inter_400Regular,
  Inter_500Medium,
  Inter_600SemiBold,
  Inter_700Bold,
} from '@expo-google-fonts/inter';
import { ActivityIndicator, View } from 'react-native';
import { SafeAreaProvider } from 'react-native-safe-area-context';
import { HomeScreen } from '@/features/capture/HomeScreen';
import { PreviewScreen } from '@/features/preview/PreviewScreen';
import { PrintScreen } from '@/features/print/PrintScreen';
import {
  generateStencil,
  reprocessStencil,
  StencilApiError,
} from '@/lib/stencilApi';
import {
  AppRoute,
  CapturedImage,
  StencilParams,
  StencilResult,
} from '@/lib/types';

const DEFAULT_PARAMS: StencilParams = {
  threshold: 0,
  invert: false,
  printerWidthMm: 58,
};

export default function App() {
  const [fontsLoaded] = useFonts({
    BebasNeue_400Regular,
    Inter_400Regular,
    Inter_500Medium,
    Inter_600SemiBold,
    Inter_700Bold,
  });

  const [route, setRoute] = useState<AppRoute>('home');
  const [capturedImage, setCapturedImage] = useState<CapturedImage | null>(
    null
  );
  const [params, setParams] = useState<StencilParams>(DEFAULT_PARAMS);
  const [stencil, setStencil] = useState<StencilResult | null>(null);
  const [processing, setProcessing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const runInitialProcessing = useCallback(
    async (image: CapturedImage, nextParams: StencilParams) => {
      setProcessing(true);
      setError(null);
      try {
        const result = await generateStencil(image, nextParams);
        setStencil(result);
      } catch (err: unknown) {
        setError(
          err instanceof StencilApiError
            ? err.message
            : 'Erro ao preparar o decalque.'
        );
      } finally {
        setProcessing(false);
      }
    },
    []
  );

  const runReprocess = useCallback(
    async (nextParams: StencilParams) => {
      if (!capturedImage) return;
      if (!stencil) {
        await runInitialProcessing(capturedImage, nextParams);
        return;
      }

      setProcessing(true);
      setError(null);
      try {
        const result = await reprocessStencil(
          stencil.jobId,
          capturedImage,
          nextParams
        );
        setStencil(result);
      } catch (err: unknown) {
        setError(
          err instanceof StencilApiError
            ? err.message
            : 'Erro ao atualizar o decalque.'
        );
      } finally {
        setProcessing(false);
      }
    },
    [capturedImage, stencil, runInitialProcessing]
  );

  const handleImageCaptured = useCallback(
    (image: CapturedImage) => {
      setCapturedImage(image);
      setParams(DEFAULT_PARAMS);
      setStencil(null);
      setRoute('preview');
      void runInitialProcessing(image, DEFAULT_PARAMS);
    },
    [runInitialProcessing]
  );

  const handleChangeParams = useCallback(
    (next: StencilParams) => {
      const shouldReprocessImmediately =
        next.invert !== params.invert ||
        next.printerWidthMm !== params.printerWidthMm;
      setParams(next);
      if (shouldReprocessImmediately) {
        void runReprocess(next);
      }
    },
    [params.invert, params.printerWidthMm, runReprocess]
  );

  const handleCommitThreshold = useCallback(
    (threshold: number) => {
      const next = { ...params, threshold };
      setParams(next);
      void runReprocess(next);
    },
    [params, runReprocess]
  );

  const handleRetake = useCallback(() => {
    setRoute('home');
    setCapturedImage(null);
    setStencil(null);
    setError(null);
  }, []);

  if (!fontsLoaded) {
    return (
      <View className="flex-1 items-center justify-center bg-zinc-950">
        <ActivityIndicator size="large" color="#ea580c" />
      </View>
    );
  }

  return (
    <SafeAreaProvider>
      <StatusBar style="light" />
      {route === 'home' ? (
        <HomeScreen onImageCaptured={handleImageCaptured} />
      ) : route === 'preview' ? (
        <PreviewScreen
          stencil={stencil}
          params={params}
          loading={processing}
          error={error}
          onChangeParams={handleChangeParams}
          onCommitThreshold={handleCommitThreshold}
          onRetake={handleRetake}
          onPrint={() => setRoute('print')}
        />
      ) : stencil ? (
        <PrintScreen
          stencil={stencil}
          onBackToPreview={() => setRoute('preview')}
          onDone={handleRetake}
        />
      ) : (
        <HomeScreen onImageCaptured={handleImageCaptured} />
      )}
    </SafeAreaProvider>
  );
}
