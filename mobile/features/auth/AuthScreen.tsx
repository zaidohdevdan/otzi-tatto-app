import React, { useState } from 'react';
import {
  KeyboardAvoidingView,
  Platform,
  Pressable,
  ScrollView,
  TextInput,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { Lock, Mail, User as UserIcon, X } from 'lucide-react-native';
import { Button, OtziLogo, StudioBackdrop, Text } from '@/components/ui';
import { cn } from '@/lib/utils';

export type AuthMode = 'login' | 'register';

export interface AuthScreenProps {
  initialMode?: AuthMode;
  loading?: boolean;
  error?: string | null;
  reason?: string | null;
  onLogin: (input: { email: string; password: string }) => void;
  onRegister: (input: {
    name: string;
    email: string;
    password: string;
  }) => void;
  onClose: () => void;
}

export function AuthScreen({
  initialMode = 'login',
  loading = false,
  error = null,
  reason = null,
  onLogin,
  onRegister,
  onClose,
}: AuthScreenProps) {
  const [mode, setMode] = useState<AuthMode>(initialMode);
  const [name, setName] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [localError, setLocalError] = useState<string | null>(null);

  const displayError = localError ?? error;

  const switchMode = (next: AuthMode) => {
    setMode(next);
    setLocalError(null);
  };

  const handleSubmit = () => {
    setLocalError(null);
    const trimmedEmail = email.trim();
    if (!trimmedEmail || !trimmedEmail.includes('@')) {
      setLocalError('Informe um e-mail válido.');
      return;
    }
    if (mode === 'register') {
      const trimmedName = name.trim();
      if (trimmedName.length < 2) {
        setLocalError('Informe seu nome (mínimo 2 caracteres).');
        return;
      }
      if (password.length < 8) {
        setLocalError('A senha deve ter pelo menos 8 caracteres.');
        return;
      }
      onRegister({
        name: trimmedName,
        email: trimmedEmail,
        password,
      });
      return;
    }
    if (!password) {
      setLocalError('Informe sua senha.');
      return;
    }
    onLogin({
      email: trimmedEmail,
      password,
    });
  };

  return (
    <SafeAreaView className="flex-1 bg-[#070607] px-5 pb-5 pt-3">
      <StudioBackdrop variant="intimate" />

      <KeyboardAvoidingView
        className="flex-1"
        behavior={Platform.OS === 'ios' ? 'padding' : undefined}
      >
        <View className="mb-4 flex-row items-center justify-between">
          <View className="flex-row items-center gap-2.5">
            <OtziLogo size="md" showAura={false} />
            <View>
              <Text className="font-sans-semibold text-[10px] uppercase tracking-[2.5px] text-stone-400">
                CONTA ÖTZI
              </Text>
              <Text variant="display" className="text-2xl leading-none">
                {mode === 'login' ? 'ENTRAR NO ATELIÊ' : 'CRIAR CONTA'}
              </Text>
            </View>
          </View>
          <Pressable
            accessibilityRole="button"
            accessibilityLabel="Continuar no modo Demo"
            onPress={onClose}
            className="h-10 w-10 items-center justify-center rounded-full border border-stone-800 bg-[#111012] active:opacity-80"
          >
            <X size={18} color="#e7e5e4" />
          </Pressable>
        </View>

        <ScrollView
          showsVerticalScrollIndicator={false}
          keyboardShouldPersistTaps="handled"
          contentContainerStyle={{ gap: 14, paddingBottom: 24 }}
        >
          {reason ? (
            <View className="rounded-xl border border-orange-500/45 bg-orange-950/35 px-3.5 py-2.5">
              <Text className="font-sans-medium text-xs leading-5 text-orange-200">
                {reason}
              </Text>
            </View>
          ) : null}

          <View className="flex-row rounded-xl border border-stone-800 bg-[#111012] p-1">
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="Aba Entrar"
              onPress={() => switchMode('login')}
              className={cn(
                'flex-1 items-center rounded-lg py-2.5',
                mode === 'login' ? 'bg-orange-600/90' : 'bg-transparent'
              )}
            >
              <Text
                className={cn(
                  'font-sans-semibold text-xs uppercase tracking-wider',
                  mode === 'login' ? 'text-[#faf7f2]' : 'text-stone-400'
                )}
              >
                Entrar
              </Text>
            </Pressable>
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="Aba Criar conta"
              onPress={() => switchMode('register')}
              className={cn(
                'flex-1 items-center rounded-lg py-2.5',
                mode === 'register' ? 'bg-orange-600/90' : 'bg-transparent'
              )}
            >
              <Text
                className={cn(
                  'font-sans-semibold text-xs uppercase tracking-wider',
                  mode === 'register' ? 'text-[#faf7f2]' : 'text-stone-400'
                )}
              >
                Criar conta
              </Text>
            </Pressable>
          </View>

          {displayError ? (
            <View
              accessible
              accessibilityRole="alert"
              className="rounded-xl border border-red-700/60 bg-red-950/60 px-3.5 py-2.5"
            >
              <Text className="font-sans-medium text-xs text-red-200">
                {displayError}
              </Text>
            </View>
          ) : null}

          <View className="gap-3 rounded-2xl border border-stone-800/90 bg-[#0d0c0e] p-4">
            {mode === 'register' ? (
              <View className="gap-1.5">
                <Text className="font-sans-semibold text-[11px] uppercase tracking-wider text-stone-400">
                  Nome completo
                </Text>
                <View className="flex-row items-center gap-2.5 rounded-xl border border-stone-800 bg-[#141316] px-3.5">
                  <UserIcon size={16} color="#a1a1aa" />
                  <TextInput
                    value={name}
                    onChangeText={setName}
                    placeholder="Seu nome ou estúdio"
                    placeholderTextColor="#71717a"
                    autoCapitalize="words"
                    accessibilityLabel="Nome"
                    className="flex-1 py-3 font-sans text-sm text-[#faf7f2]"
                  />
                </View>
              </View>
            ) : null}

            <View className="gap-1.5">
              <Text className="font-sans-semibold text-[11px] uppercase tracking-wider text-stone-400">
                E-mail
              </Text>
              <View className="flex-row items-center gap-2.5 rounded-xl border border-stone-800 bg-[#141316] px-3.5">
                <Mail size={16} color="#a1a1aa" />
                <TextInput
                  value={email}
                  onChangeText={setEmail}
                  placeholder="tatuador@estudio.com"
                  placeholderTextColor="#71717a"
                  keyboardType="email-address"
                  autoCapitalize="none"
                  autoCorrect={false}
                  accessibilityLabel="E-mail"
                  className="flex-1 py-3 font-sans text-sm text-[#faf7f2]"
                />
              </View>
            </View>

            <View className="gap-1.5">
              <Text className="font-sans-semibold text-[11px] uppercase tracking-wider text-stone-400">
                Senha {mode === 'register' ? '(mín. 8 caracteres)' : ''}
              </Text>
              <View className="flex-row items-center gap-2.5 rounded-xl border border-stone-800 bg-[#141316] px-3.5">
                <Lock size={16} color="#a1a1aa" />
                <TextInput
                  value={password}
                  onChangeText={setPassword}
                  placeholder="••••••••"
                  placeholderTextColor="#71717a"
                  secureTextEntry
                  autoCapitalize="none"
                  accessibilityLabel="Senha"
                  className="flex-1 py-3 font-sans text-sm text-[#faf7f2]"
                />
              </View>
            </View>

            <View className="mt-2">
              <Button
                label={
                  mode === 'login' ? 'Entrar na conta' : 'Criar minha conta'
                }
                variant="primary"
                loading={loading}
                onPress={handleSubmit}
                accessibilityLabel={
                  mode === 'login' ? 'Entrar na conta' : 'Criar minha conta'
                }
              />
            </View>
          </View>

          <Pressable
            accessibilityRole="button"
            onPress={onClose}
            className="items-center py-2 active:opacity-80"
          >
            <Text className="font-sans-medium text-xs text-stone-400">
              Continuar no modo Demo sem conta
            </Text>
          </Pressable>
        </ScrollView>
      </KeyboardAvoidingView>
    </SafeAreaView>
  );
}
