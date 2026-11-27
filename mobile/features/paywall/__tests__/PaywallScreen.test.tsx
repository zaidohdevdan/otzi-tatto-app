import React from 'react';
import { fireEvent, render, screen } from '@testing-library/react-native';
import { PaywallScreen } from '@/features/paywall/PaywallScreen';
import { DEFAULT_DEMO_PLAN } from '@/lib/stencilApi';

describe('PaywallScreen', () => {
  it('renders Demo, Plus, and Pro SaaS tiers with prices and RECOMENDADO badge', async () => {
    const onSelectTier = jest.fn();
    const onClose = jest.fn();

    await render(
      <PaywallScreen
        plan={DEFAULT_DEMO_PLAN}
        reason="Assine o plano Plus ou Pro para baixar e compartilhar sem marca d'água."
        onSelectTier={onSelectTier}
        onClose={onClose}
      />
    );

    expect(screen.getByText('ESCOLHA SEU PLANO')).toBeTruthy();
    expect(screen.getByText('DEMO')).toBeTruthy();
    expect(screen.getByText('PLUS')).toBeTruthy();
    expect(screen.getByText('PRO')).toBeTruthy();
    expect(screen.getByText('Grátis')).toBeTruthy();
    expect(screen.getByText('R$ 29,90/mês')).toBeTruthy();
    expect(screen.getByText('R$ 59,90/mês')).toBeTruthy();
    expect(screen.getByText('RECOMENDADO')).toBeTruthy();
    expect(
      screen.getByText(
        "Assine o plano Plus ou Pro para baixar e compartilhar sem marca d'água."
      )
    ).toBeTruthy();

    await fireEvent.press(screen.getByLabelText('Assinar Plus'));
    expect(onSelectTier).toHaveBeenCalledWith('plus');

    await fireEvent.press(screen.getByLabelText('Assinar Pro'));
    expect(onSelectTier).toHaveBeenCalledWith('pro');

    await fireEvent.press(screen.getByLabelText('Fechar tela de planos'));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('shows guest auth CTA when logged out and user info + logout when logged in', async () => {
    const onOpenAuth = jest.fn();
    const onLogout = jest.fn();

    const view = await render(
      <PaywallScreen
        plan={DEFAULT_DEMO_PLAN}
        user={null}
        onOpenAuth={onOpenAuth}
        onSelectTier={jest.fn()}
        onClose={jest.fn()}
      />
    );

    await fireEvent.press(screen.getByLabelText('Entrar ou criar conta'));
    expect(onOpenAuth).toHaveBeenCalledTimes(1);

    await view.rerender(
      <PaywallScreen
        plan={DEFAULT_DEMO_PLAN}
        user={{ id: 'usr_1', name: 'Carlos Ink', email: 'carlos@ink.com' }}
        onLogout={onLogout}
        onSelectTier={jest.fn()}
        onClose={jest.fn()}
      />
    );

    expect(screen.getByText('Carlos Ink')).toBeTruthy();
    expect(screen.getByText('carlos@ink.com')).toBeTruthy();
    await fireEvent.press(screen.getByLabelText('Sair da conta'));
    expect(onLogout).toHaveBeenCalledTimes(1);
  });

  it('renders restore purchases button, restore confirmation, and subscription status banner', async () => {
    const onRestore = jest.fn();
    const activeProPlan = {
      ...DEFAULT_DEMO_PLAN,
      tier: 'pro' as const,
      entitlements: DEFAULT_DEMO_PLAN.plans[2],
      subscriptionStatus: 'canceled' as const,
      expiresAt: '2026-12-26T12:00:00Z',
    };

    await render(
      <PaywallScreen
        plan={activeProPlan}
        restoreMessage="Assinatura Pro restaurada com sucesso."
        onRestorePurchases={onRestore}
        onSelectTier={jest.fn()}
        onClose={jest.fn()}
      />
    );

    expect(
      screen.getByText('Assinatura Pro restaurada com sucesso.')
    ).toBeTruthy();
    expect(
      screen.getByText(/Renovação cancelada · acesso ativo até/)
    ).toBeTruthy();
    await fireEvent.press(screen.getByLabelText('Restaurar compras'));
    expect(onRestore).toHaveBeenCalledTimes(1);
  });
});
