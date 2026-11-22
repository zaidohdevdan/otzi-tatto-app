import React, { useState } from 'react';
import { ActivityIndicator, Image, Pressable, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import Slider from '@react-native-community/slider';
import {
  Check,
  Contrast,
  Download,
  Printer,
  RotateCcw,
  Share2,
} from 'lucide-react-native';
import { Button, Text } from '@/components/ui';
import {
  downloadStencilImage,
  shareStencilImage,
  StencilExportError,
} from '@/lib/stencilExport';
import { PrinterWidthMm, StencilParams, StencilResult } from '@/lib/types';
import { cn } from '@/lib/utils';

export interface PreviewScreenProps {
  stencil: StencilResult | null;
  params: StencilParams;
  loading: boolean;
  error: string | null;
  onChangeParams: (next: StencilParams) => void;
  onCommitThreshold: (threshold: number) => void;
  onRetake: () => void;
  onPrint: () => void;
}

export function PreviewScreen({
  stencil,
  params,
  loading,
  error,
  onChangeParams,
  onCommitThreshold,
  onRetake,
  onPrint,
}: PreviewScreenProps) {
  const [exporting, setExporting] = useState<'share' | 'download' | null>(null);
  const [exportFeedback, setExportFeedback] = useState<{
    type: 'success' | 'error';
    message: string;
  } | null>(null);

  const toggleInvert = () => {
    onChangeParams({ ...params, invert: !params.invert });
  };

  const setPrinterWidth = (printerWidthMm: PrinterWidthMm) => {
    if (params.printerWidthMm !== printerWidthMm) {
      onChangeParams({ ...params, printerWidthMm });
    }
  };

  const handleShare = async () => {
    if (!stencil) return;
    setExportFeedback(null);
    setExporting('share');
    try {
      await shareStencilImage(stencil.previewUri, stencil.jobId);
    } catch (err: unknown) {
      setExportFeedback({
        type: 'error',
        message:
          err instanceof StencilExportError
            ? err.message
            : 'Não foi possível compartilhar o decalque.',
      });
    } finally {
      setExporting(null);
    }
  };

  const handleDownload = async () => {
    if (!stencil) return;
    setExportFeedback(null);
    setExporting('download');
    try {
      const outcome = await downloadStencilImage(
        stencil.previewUri,
        stencil.jobId
      );
      if (outcome === 'saved') {
        setExportFeedback({
          type: 'success',
          message: 'Decalque salvo na galeria.',
        });
      }
    } catch (err: unknown) {
      setExportFeedback({
        type: 'error',
        message:
          err instanceof StencilExportError
            ? err.message
            : 'Não foi possível salvar o decalque na galeria.',
      });
    } finally {
      setExporting(null);
    }
  };

  const displayError =
    error ?? (exportFeedback?.type === 'error' ? exportFeedback.message : null);

  return (
    <SafeAreaView className="flex-1 bg-zinc-950 px-5 pb-6 pt-3">
      {/* Header */}
      <View className="mb-3 flex-row items-center justify-between">
        <View>
          <Text variant="display" className="text-3xl leading-none">
            PREVIEW DO DECALQUE
          </Text>
          {stencil ? (
            <Text variant="caption" className="mt-1">
              {stencil.widthPx}×{stencil.heightPx} px ·{' '}
              {stencil.algorithm.toUpperCase()} · {stencil.processingMs} ms
            </Text>
          ) : null}
        </View>

        {/* Paper width selector */}
        <View className="flex-row rounded-lg border border-zinc-800 bg-zinc-900 p-1">
          {([58, 80] as const).map((mm) => {
            const active = params.printerWidthMm === mm;
            return (
              <Pressable
                key={mm}
                accessibilityRole="button"
                accessibilityLabel={`Largura ${mm} milímetros`}
                accessibilityState={{ selected: active }}
                onPress={() => setPrinterWidth(mm)}
                className={cn(
                  'min-h-[36px] justify-center rounded-md px-3 active:opacity-80',
                  active ? 'bg-zinc-800' : 'bg-transparent'
                )}
              >
                <Text
                  className={cn(
                    'font-sans-semibold text-xs',
                    active ? 'text-white' : 'text-zinc-400'
                  )}
                >
                  {mm}mm
                </Text>
              </Pressable>
            );
          })}
        </View>
      </View>

      {/* Pure White Decalque Canvas */}
      <View className="flex-1 overflow-hidden rounded-lg border border-zinc-800 bg-white">
        {stencil?.previewUri ? (
          <Image
            source={{ uri: stencil.previewUri }}
            resizeMode="contain"
            className="h-full w-full"
            accessibilityLabel="Pré-visualização do decalque em fundo branco"
          />
        ) : null}

        {loading ? (
          <View className="absolute inset-0 items-center justify-center bg-zinc-950/80">
            <ActivityIndicator size="large" color="#ea580c" />
            <Text className="mt-3 font-sans-semibold text-base text-white">
              Preparando decalque…
            </Text>
          </View>
        ) : null}
      </View>

      {displayError ? (
        <View
          accessible
          accessibilityRole="alert"
          className="mt-3 rounded-lg border border-red-700/60 bg-red-950/60 px-4 py-2.5"
        >
          <Text className="font-sans-medium text-sm text-red-300">
            {displayError}
          </Text>
        </View>
      ) : exportFeedback?.type === 'success' ? (
        <View
          accessible
          accessibilityRole="alert"
          className="mt-3 flex-row items-center gap-2 rounded-lg border border-emerald-700/60 bg-emerald-950/50 px-4 py-2.5"
        >
          <Check size={16} color="#34d399" />
          <Text className="font-sans-medium text-sm text-emerald-300">
            {exportFeedback.message}
          </Text>
        </View>
      ) : null}

      {/* Minimal Adjustments: Threshold Slider + Invert */}
      <View className="mt-3 rounded-lg border border-zinc-800 bg-zinc-900 px-4 py-3">
        <View className="flex-row items-center justify-between">
          <Text className="font-sans-semibold text-sm text-white">
            Limiar do traço
          </Text>
          <Text variant="caption" className="text-zinc-300">
            {params.threshold > 0 ? `+${params.threshold}` : params.threshold}
          </Text>
        </View>

        <Slider
          minimumValue={-50}
          maximumValue={50}
          step={1}
          value={params.threshold}
          onValueChange={(val: number) =>
            onChangeParams({ ...params, threshold: Math.round(val) })
          }
          onSlidingComplete={(val: number) =>
            onCommitThreshold(Math.round(val))
          }
          minimumTrackTintColor="#ea580c"
          maximumTrackTintColor="#3f3f46"
          thumbTintColor="#ffffff"
          accessibilityLabel="Ajustar limiar do decalque"
          style={{ height: 40, marginTop: 2 }}
        />

        <Pressable
          accessibilityRole="switch"
          accessibilityLabel="Inverter preto e branco"
          accessibilityState={{ checked: params.invert }}
          onPress={toggleInvert}
          className={cn(
            'mt-1 min-h-[48px] flex-row items-center justify-between rounded-lg border px-3.5 active:opacity-80',
            params.invert
              ? 'border-orange-600/60 bg-orange-600/15'
              : 'border-zinc-800 bg-zinc-950'
          )}
        >
          <View className="flex-row items-center gap-2.5">
            <Contrast size={18} color={params.invert ? '#fb923c' : '#a1a1aa'} />
            <Text className="font-sans-medium text-sm text-white">
              Inverter cores
            </Text>
          </View>
          <Text
            className={cn(
              'font-sans-semibold text-xs uppercase',
              params.invert ? 'text-orange-400' : 'text-zinc-400'
            )}
          >
            {params.invert ? 'Ativo' : 'Desligado'}
          </Text>
        </Pressable>
      </View>

      {/* Secondary Export Actions: Compartilhar & Baixar */}
      <View className="mt-3 flex-row gap-3">
        <View className="flex-1">
          <Button
            label="Compartilhar"
            variant="secondary"
            loading={exporting === 'share'}
            disabled={loading || !stencil || exporting !== null}
            onPress={handleShare}
            icon={<Share2 size={18} color="#ffffff" />}
            accessibilityLabel="Compartilhar imagem do decalque"
          />
        </View>
        <View className="flex-1">
          <Button
            label="Baixar"
            variant="secondary"
            loading={exporting === 'download'}
            disabled={loading || !stencil || exporting !== null}
            onPress={handleDownload}
            icon={<Download size={18} color="#ffffff" />}
            accessibilityLabel="Baixar decalque na galeria"
          />
        </View>
      </View>

      {/* Primary Bottom Actions: Refazer (outline) & Imprimir (primary orange) */}
      <View className="mt-3 flex-row gap-3">
        <View className="flex-1">
          <Button
            label="Refazer"
            variant="outline"
            onPress={onRetake}
            icon={<RotateCcw size={18} color="#ffffff" />}
            accessibilityLabel="Refazer foto da arte"
          />
        </View>
        <View className="flex-[1.4]">
          <Button
            label="Imprimir"
            variant="primary"
            disabled={loading || !stencil}
            onPress={onPrint}
            icon={<Printer size={18} color="#ffffff" />}
            accessibilityLabel="Imprimir decalque na impressora térmica"
          />
        </View>
      </View>
    </SafeAreaView>
  );
}
