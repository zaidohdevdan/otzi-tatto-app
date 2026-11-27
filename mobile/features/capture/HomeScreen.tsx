import React from 'react';
import { Pressable, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import {
  Camera,
  Crown,
  Image as ImageIcon,
  Lock,
  Sparkles,
  User as UserIcon,
} from 'lucide-react-native';
import { Button, OtziLogo, StudioBackdrop, Text } from '@/components/ui';
import { AuthUser, CapturedImage, PlanTier } from '@/lib/types';
import { useCapture } from './useCapture';

export interface HomeScreenProps {
  planTier?: PlanTier;
  user?: AuthUser | null;
  onOpenAuth?: () => void;
  onOpenPaywall?: () => void;
  onImageCaptured: (image: CapturedImage) => void;
}

export function HomeScreen({
  planTier = 'demo',
  user = null,
  onOpenAuth,
  onOpenPaywall,
  onImageCaptured,
}: HomeScreenProps) {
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
    <SafeAreaView className="flex-1 bg-[#070607] px-6 pb-6 pt-4">
      <StudioBackdrop variant="intimate" />

      {/* Minimal Top Atelier Signature + Account & Tier Pills */}
      <View className="mt-1 flex-row items-center justify-between gap-2">
        <View className="flex-row items-center gap-2">
          <View className="h-1 w-1 rounded-full bg-red-500/75" />
          <Text className="font-sans-medium text-[10px] uppercase tracking-[3px] text-stone-400">
            ATELIÊ PARTICULAR
          </Text>
        </View>
        <View className="flex-row items-center gap-2">
          {onOpenAuth ? (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={
                user ? `Conta ${user.name}` : 'Entrar ou criar conta'
              }
              onPress={onOpenAuth}
              className="flex-row items-center gap-1 rounded-full border border-stone-800 bg-[#111012] px-2.5 py-1 active:opacity-80"
            >
              <UserIcon size={12} color="#d6d3d1" />
              <Text className="font-sans-semibold text-[10px] text-stone-200">
                {user ? user.name.trim().split(/\s+/)[0] : 'Entrar'}
              </Text>
            </Pressable>
          ) : null}
          {onOpenPaywall ? (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={`Plano atual ${planTier}, abrir planos`}
              onPress={onOpenPaywall}
              className="flex-row items-center gap-1.5 rounded-full border border-orange-500/50 bg-[#18120e] px-3 py-1 active:opacity-80"
            >
              {planTier === 'pro' ? (
                <Crown size={12} color="#fb923c" />
              ) : planTier === 'plus' ? (
                <Sparkles size={12} color="#fb923c" />
              ) : (
                <Lock size={12} color="#fb923c" />
              )}
              <Text className="font-sans-bold text-[10px] uppercase tracking-wider text-orange-300">
                {planTier === 'demo'
                  ? 'DEMO · Assinar'
                  : planTier === 'plus'
                    ? 'PLUS'
                    : 'PRO'}
              </Text>
            </Pressable>
          ) : null}
        </View>
      </View>

      {/* Intimate Centered Sanctuary Hero */}
      <View className="flex-1 items-center justify-center py-4">
        <OtziLogo size="xl" showAura />

        <Text
          variant="display"
          className="mt-6 text-center text-5xl leading-none tracking-[5px] text-[#f7f1e8]"
        >
          ÖTZI TATTOO
        </Text>

        <View className="my-3.5 h-[1px] w-10 bg-red-600/65" />

        <Text className="max-w-[280px] text-center font-sans text-sm leading-6 text-stone-300">
          Da sua referência ao decalque perfeito, no ritmo do seu traço.
        </Text>

        <Text className="mt-4 max-w-[300px] text-center font-sans-medium text-[11px] leading-5 tracking-wide text-stone-500">
          Realismo P&B · Colorido · Pontilhado · Lineart · Blackwork · Dotwork
        </Text>
      </View>

      {error ? (
        <View
          accessible
          accessibilityRole="alert"
          className="mb-3 rounded-xl border border-red-600/55 bg-red-950/55 px-4 py-2.5"
        >
          <Text className="text-center font-sans-medium text-sm text-red-200">
            {error}
          </Text>
        </View>
      ) : null}

      {/* Velvet Bottom Action Dock */}
      <View className="rounded-2xl border border-stone-800/80 bg-[#0e0c0c]/90 p-3.5">
        <View className="gap-2.5">
          <Button
            label="Tirar foto da arte"
            variant="primary"
            loading={capturing}
            onPress={handleCamera}
            icon={<Camera size={20} color="#faf7f2" />}
            accessibilityLabel="Tirar foto da arte com a câmera"
          />
          <Button
            label="Escolher da galeria"
            variant="outline"
            disabled={capturing}
            onPress={handleGallery}
            icon={<ImageIcon size={20} color="#faf7f2" />}
            accessibilityLabel="Escolher foto da arte na galeria"
          />
        </View>

        <Text className="mt-3 text-center font-sans text-[11px] text-stone-500">
          Extração da pele e 6 refinos prontos para salvar e compartilhar
        </Text>
      </View>
    </SafeAreaView>
  );
}
