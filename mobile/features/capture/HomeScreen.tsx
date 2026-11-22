import React from 'react';
import { View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import {
  Camera,
  Image as ImageIcon,
  Printer,
  ShieldCheck,
  SlidersHorizontal,
} from 'lucide-react-native';
import { Badge, Button, Card, Text } from '@/components/ui';
import { CapturedImage } from '@/lib/types';
import { useCapture } from './useCapture';

export interface HomeScreenProps {
  onImageCaptured: (image: CapturedImage) => void;
}

export function HomeScreen({ onImageCaptured }: HomeScreenProps) {
  const { capturing, error, takePhoto, pickFromGallery } = useCapture();

  const handleCamera = async () => {
    const image = await takePhoto();
    if (image) {
      onImageCaptured(image);
    }
  };

  const handleGallery = async () => {
    const image = await pickFromGallery();
    if (image) {
      onImageCaptured(image);
    }
  };

  return (
    <SafeAreaView className="flex-1 bg-zinc-950 px-5 pb-6 pt-4">
      {/* Header & Brand */}
      <View className="mt-2">
        <View className="flex-row items-center justify-between">
          <Text variant="display" className="text-5xl leading-none">
            ÖTZI TATTOO
          </Text>
          <View className="rounded-lg border border-zinc-800 bg-zinc-900 px-2.5 py-1">
            <Text variant="caption" className="text-zinc-300">
              58 / 80 MM
            </Text>
          </View>
        </View>

        <Text variant="muted" className="mt-2 text-base text-zinc-300">
          Do celular para a pele. Sem Photoshop.
        </Text>

        <Badge
          label="Sem IA: 100% fiel ao seu traço original"
          variant="accent"
          icon={<ShieldCheck size={15} color="#fb923c" />}
          className="mt-4"
        />
      </View>

      {/* Utilitarian 3-Step Summary */}
      <View className="flex-1 justify-center py-6">
        <Card className="gap-4 border-zinc-800/90 bg-zinc-900/90 p-5">
          <Text
            variant="caption"
            className="uppercase tracking-widest text-zinc-400"
          >
            Fluxo direto em 3 toques
          </Text>

          <View className="flex-row items-center gap-3.5">
            <View className="h-10 w-10 items-center justify-center rounded-lg bg-zinc-800">
              <Camera size={20} color="#ea580c" />
            </View>
            <View className="flex-1">
              <Text className="font-sans-semibold text-sm text-white">
                1. Fotografe a arte
              </Text>
              <Text variant="muted" className="text-xs">
                Line art, flash ou lettering direto do papel
              </Text>
            </View>
          </View>

          <View className="flex-row items-center gap-3.5">
            <View className="h-10 w-10 items-center justify-center rounded-lg bg-zinc-800">
              <SlidersHorizontal size={20} color="#a1a1aa" />
            </View>
            <View className="flex-1">
              <Text className="font-sans-semibold text-sm text-white">
                2. Ajuste o limiar
              </Text>
              <Text variant="muted" className="text-xs">
                Binarização determinística sem distorcer o traço
              </Text>
            </View>
          </View>

          <View className="flex-row items-center gap-3.5">
            <View className="h-10 w-10 items-center justify-center rounded-lg bg-zinc-800">
              <Printer size={20} color="#a1a1aa" />
            </View>
            <View className="flex-1">
              <Text className="font-sans-semibold text-sm text-white">
                3. Imprima na térmica
              </Text>
              <Text variant="muted" className="text-xs">
                Envio direto via Bluetooth ESC/POS
              </Text>
            </View>
          </View>
        </Card>

        {error ? (
          <View
            accessible
            accessibilityRole="alert"
            className="mt-4 rounded-lg border border-red-700/60 bg-red-950/60 px-4 py-3"
          >
            <Text className="font-sans-medium text-sm text-red-300">
              {error}
            </Text>
          </View>
        ) : null}
      </View>

      {/* Thumb-friendly Bottom CTAs */}
      <View className="gap-3">
        <Button
          label="Tirar foto da arte"
          variant="primary"
          loading={capturing}
          onPress={handleCamera}
          icon={<Camera size={20} color="#ffffff" />}
          accessibilityLabel="Tirar foto da arte com a câmera"
        />
        <Button
          label="Escolher da galeria"
          variant="outline"
          disabled={capturing}
          onPress={handleGallery}
          icon={<ImageIcon size={20} color="#ffffff" />}
          accessibilityLabel="Escolher foto da arte na galeria"
        />
      </View>
    </SafeAreaView>
  );
}
