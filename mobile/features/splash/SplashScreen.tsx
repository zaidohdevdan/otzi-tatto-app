import React, { useCallback, useEffect, useRef } from 'react';
import { Animated, Pressable, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { OtziLogo, StudioBackdrop, Text } from '@/components/ui';

export interface SplashScreenProps {
  onFinish: () => void;
  durationMs?: number;
}

export function SplashScreen({
  onFinish,
  durationMs = 1850,
}: SplashScreenProps) {
  const screenOpacity = useRef(new Animated.Value(1)).current;
  const logoOpacity = useRef(new Animated.Value(0)).current;
  const logoScale = useRef(new Animated.Value(0.9)).current;
  const titleOpacity = useRef(new Animated.Value(0)).current;
  const titleTranslateY = useRef(new Animated.Value(10)).current;
  const finishedRef = useRef(false);
  const fadeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const doneTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const completeOnce = useCallback(() => {
    if (finishedRef.current) return;
    finishedRef.current = true;
    if (fadeTimerRef.current) {
      clearTimeout(fadeTimerRef.current);
      fadeTimerRef.current = null;
    }
    if (doneTimerRef.current) {
      clearTimeout(doneTimerRef.current);
      doneTimerRef.current = null;
    }
    onFinish();
  }, [onFinish]);

  useEffect(() => {
    const enterAnim = Animated.parallel([
      Animated.timing(logoOpacity, {
        toValue: 1,
        duration: 620,
        useNativeDriver: true,
      }),
      Animated.timing(logoScale, {
        toValue: 1,
        duration: 720,
        useNativeDriver: true,
      }),
      Animated.sequence([
        Animated.delay(220),
        Animated.parallel([
          Animated.timing(titleOpacity, {
            toValue: 1,
            duration: 520,
            useNativeDriver: true,
          }),
          Animated.timing(titleTranslateY, {
            toValue: 0,
            duration: 520,
            useNativeDriver: true,
          }),
        ]),
      ]),
    ]);
    enterAnim.start();

    const holdMs = Math.max(900, durationMs - 360);
    fadeTimerRef.current = setTimeout(() => {
      Animated.timing(screenOpacity, {
        toValue: 0,
        duration: 360,
        useNativeDriver: true,
      }).start(() => {
        completeOnce();
      });
    }, holdMs);

    doneTimerRef.current = setTimeout(completeOnce, durationMs + 80);

    return () => {
      enterAnim.stop();
      if (fadeTimerRef.current) {
        clearTimeout(fadeTimerRef.current);
        fadeTimerRef.current = null;
      }
      if (doneTimerRef.current) {
        clearTimeout(doneTimerRef.current);
        doneTimerRef.current = null;
      }
    };
  }, [
    completeOnce,
    durationMs,
    logoOpacity,
    logoScale,
    screenOpacity,
    titleOpacity,
    titleTranslateY,
  ]);

  return (
    <Animated.View style={{ flex: 1, opacity: screenOpacity }}>
      <Pressable
        testID="splash-screen"
        accessibilityRole="button"
        accessibilityLabel="Pular tela inicial"
        onPress={completeOnce}
        className="flex-1 bg-[#070607]"
      >
        <StudioBackdrop variant="intimate" />
        <SafeAreaView className="flex-1 items-center justify-between px-6 py-10">
          <View className="h-4" />

          <View className="items-center">
            <Animated.View
              style={{
                opacity: logoOpacity,
                transform: [{ scale: logoScale }],
              }}
            >
              <OtziLogo size="xl" showAura />
            </Animated.View>

            <Animated.View
              className="mt-6 items-center"
              style={{
                opacity: titleOpacity,
                transform: [{ translateY: titleTranslateY }],
              }}
            >
              <Text
                variant="display"
                className="text-center text-5xl leading-none tracking-[6px] text-[#f7f1e8]"
              >
                ÖTZI TATTOO
              </Text>
              <View className="my-3 h-[1px] w-10 bg-red-600/65" />
              <Text className="text-center font-sans-medium text-[10px] uppercase tracking-[3.5px] text-stone-400">
                ATELIÊ DE DECALQUE & REFINO
              </Text>
            </Animated.View>
          </View>

          <Text className="font-sans text-[11px] tracking-wider text-stone-600">
            Toque para entrar
          </Text>
        </SafeAreaView>
      </Pressable>
    </Animated.View>
  );
}
