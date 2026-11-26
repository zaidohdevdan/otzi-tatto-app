import React from 'react';
import { fireEvent, render, screen } from '@testing-library/react-native';
import { AuthScreen } from '@/features/auth/AuthScreen';

describe('AuthScreen', () => {
  it('validates fields and submits login credentials', async () => {
    const onLogin = jest.fn();
    const onRegister = jest.fn();
    const onClose = jest.fn();

    await render(
      <AuthScreen
        reason="Crie uma conta ou entre para ativar o plano Plus."
        onLogin={onLogin}
        onRegister={onRegister}
        onClose={onClose}
      />
    );

    expect(
      screen.getByText('Crie uma conta ou entre para ativar o plano Plus.')
    ).toBeTruthy();

    await fireEvent.changeText(
      screen.getByLabelText('E-mail'),
      'studio@otzi.com'
    );
    await fireEvent.changeText(screen.getByLabelText('Senha'), 'segredo123');
    await fireEvent.press(screen.getByLabelText('Entrar na conta'));

    expect(onLogin).toHaveBeenCalledWith({
      email: 'studio@otzi.com',
      password: 'segredo123',
    });
    expect(onRegister).not.toHaveBeenCalled();

    await fireEvent.press(screen.getByText('Continuar no modo Demo sem conta'));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('switches to register tab, validates password length, and submits registration', async () => {
    const onLogin = jest.fn();
    const onRegister = jest.fn();

    await render(
      <AuthScreen
        onLogin={onLogin}
        onRegister={onRegister}
        onClose={jest.fn()}
      />
    );

    await fireEvent.press(screen.getByLabelText('Aba Criar conta'));
    await fireEvent.changeText(screen.getByLabelText('Nome'), 'Maria Silva');
    await fireEvent.changeText(
      screen.getByLabelText('E-mail'),
      'maria@ink.com'
    );
    await fireEvent.changeText(screen.getByLabelText('Senha'), '123');
    await fireEvent.press(screen.getByLabelText('Criar minha conta'));

    expect(
      screen.getByText('A senha deve ter pelo menos 8 caracteres.')
    ).toBeTruthy();
    expect(onRegister).not.toHaveBeenCalled();

    await fireEvent.changeText(screen.getByLabelText('Senha'), 'senhaForte123');
    await fireEvent.press(screen.getByLabelText('Criar minha conta'));

    expect(onRegister).toHaveBeenCalledWith({
      name: 'Maria Silva',
      email: 'maria@ink.com',
      password: 'senhaForte123',
    });
  });
});
