import React from 'react';
import {
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react-native';
import { HomeScreen } from '@/features/capture/HomeScreen';
import * as ImagePicker from 'expo-image-picker';

jest.mock('expo-image-picker', () => ({
  requestCameraPermissionsAsync: jest.fn(),
  launchCameraAsync: jest.fn(),
  requestMediaLibraryPermissionsAsync: jest.fn(),
  launchImageLibraryAsync: jest.fn(),
}));

describe('HomeScreen', () => {
  beforeEach(() => {
    jest.clearAllMocks();
  });

  it('renders intimate atelier brand, tagline, 6-style line and both capture CTAs', async () => {
    await render(<HomeScreen onImageCaptured={jest.fn()} />);

    expect(screen.getByText('ÖTZI TATTOO')).toBeTruthy();
    expect(screen.getByText('ATELIÊ PARTICULAR')).toBeTruthy();
    expect(
      screen.getByText(
        'Da sua referência ao decalque perfeito, no ritmo do seu traço.'
      )
    ).toBeTruthy();
    expect(
      screen.getByText(
        'Realismo P&B · Colorido · Pontilhado · Lineart · Blackwork · Dotwork'
      )
    ).toBeTruthy();
    expect(screen.getByLabelText('Emblema Ötzi Tattoo')).toBeTruthy();
    expect(screen.getByText('Tirar foto da arte')).toBeTruthy();
    expect(screen.getByText('Escolher da galeria')).toBeTruthy();
  });

  it('captures photo from camera and invokes onImageCaptured', async () => {
    (ImagePicker.requestCameraPermissionsAsync as jest.Mock).mockResolvedValue({
      granted: true,
    });
    (ImagePicker.launchCameraAsync as jest.Mock).mockResolvedValue({
      canceled: false,
      assets: [
        {
          uri: 'file:///tmp/photo.jpg',
          width: 1000,
          height: 1500,
          fileSize: 250000,
          mimeType: 'image/jpeg',
        },
      ],
    });

    const onImageCaptured = jest.fn();
    await render(<HomeScreen onImageCaptured={onImageCaptured} />);

    await fireEvent.press(screen.getByText('Tirar foto da arte'));

    await waitFor(() => {
      expect(onImageCaptured).toHaveBeenCalledWith({
        uri: 'file:///tmp/photo.jpg',
        width: 1000,
        height: 1500,
        fileSize: 250000,
        mimeType: 'image/jpeg',
      });
    });
  });

  it('shows clear error message when camera permission is denied', async () => {
    (ImagePicker.requestCameraPermissionsAsync as jest.Mock).mockResolvedValue({
      granted: false,
    });

    await render(<HomeScreen onImageCaptured={jest.fn()} />);
    await fireEvent.press(screen.getByText('Tirar foto da arte'));

    await waitFor(() => {
      expect(
        screen.getByText(
          'Permissão da câmera negada. Ative o acesso à câmera nas configurações do aparelho.'
        )
      ).toBeTruthy();
    });
  });

  it('renders interactive SaaS tier pill when onOpenPaywall is provided', async () => {
    const onOpenPaywall = jest.fn();
    await render(
      <HomeScreen
        planTier="demo"
        onOpenPaywall={onOpenPaywall}
        onImageCaptured={jest.fn()}
      />
    );

    const pill = screen.getByLabelText('Plano atual demo, abrir planos');
    expect(pill).toBeTruthy();
    await fireEvent.press(pill);
    expect(onOpenPaywall).toHaveBeenCalledTimes(1);
  });

  it('renders account pill when onOpenAuth is provided', async () => {
    const onOpenAuth = jest.fn();
    const view = await render(
      <HomeScreen onOpenAuth={onOpenAuth} onImageCaptured={jest.fn()} />
    );

    const guestBtn = screen.getByLabelText('Entrar ou criar conta');
    expect(guestBtn).toBeTruthy();
    await fireEvent.press(guestBtn);
    expect(onOpenAuth).toHaveBeenCalledTimes(1);

    await view.rerender(
      <HomeScreen
        user={{ id: 'usr_1', name: 'Marina Ink', email: 'marina@ink.com' }}
        onOpenAuth={onOpenAuth}
        onImageCaptured={jest.fn()}
      />
    );
    expect(screen.getByText('Marina')).toBeTruthy();
  });
});
