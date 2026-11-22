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

  it('renders brand, non-AI badge, tagline and both capture CTAs', async () => {
    await render(<HomeScreen onImageCaptured={jest.fn()} />);

    expect(screen.getByText('ÖTZI TATTOO')).toBeTruthy();
    expect(
      screen.getByText('Do celular para a pele. Sem Photoshop.')
    ).toBeTruthy();
    expect(
      screen.getByText('Sem IA: 100% fiel ao seu traço original')
    ).toBeTruthy();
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
});
