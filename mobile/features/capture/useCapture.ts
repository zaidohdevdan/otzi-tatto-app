import { useState, useCallback } from 'react';
import * as ImagePicker from 'expo-image-picker';
import { CapturedImage } from '@/lib/types';
import { validateImageForUpload, StencilApiError } from '@/lib/stencilApi';

interface UseCaptureResult {
  capturing: boolean;
  error: string | null;
  clearError: () => void;
  takePhoto: () => Promise<CapturedImage | null>;
  pickFromGallery: () => Promise<CapturedImage | null>;
}

function mapAssetToCapturedImage(
  asset: ImagePicker.ImagePickerAsset
): CapturedImage {
  const captured: CapturedImage = {
    uri: asset.uri,
    width: asset.width,
    height: asset.height,
    fileSize: asset.fileSize,
    mimeType: asset.mimeType ?? 'image/jpeg',
  };
  validateImageForUpload(captured);
  return captured;
}

export function useCapture(): UseCaptureResult {
  const [capturing, setCapturing] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const clearError = useCallback(() => setError(null), []);

  const takePhoto = useCallback(async (): Promise<CapturedImage | null> => {
    setError(null);
    setCapturing(true);
    try {
      const permission = await ImagePicker.requestCameraPermissionsAsync();
      if (!permission.granted) {
        setError(
          'Permissão da câmera negada. Ative o acesso à câmera nas configurações do aparelho.'
        );
        return null;
      }

      const result = await ImagePicker.launchCameraAsync({
        mediaTypes: ['images'],
        allowsEditing: true,
        quality: 0.92,
        exif: true,
      });

      if (result.canceled || result.assets.length === 0) {
        return null;
      }

      return mapAssetToCapturedImage(result.assets[0]);
    } catch (err: unknown) {
      if (err instanceof StencilApiError) {
        setError(err.message);
      } else {
        setError('Não foi possível abrir a câmera. Tente novamente.');
      }
      return null;
    } finally {
      setCapturing(false);
    }
  }, []);

  const pickFromGallery =
    useCallback(async (): Promise<CapturedImage | null> => {
      setError(null);
      setCapturing(true);
      try {
        const permission =
          await ImagePicker.requestMediaLibraryPermissionsAsync();
        if (!permission.granted) {
          setError(
            'Permissão da galeria negada. Ative o acesso às fotos nas configurações do aparelho.'
          );
          return null;
        }

        const result = await ImagePicker.launchImageLibraryAsync({
          mediaTypes: ['images'],
          allowsEditing: true,
          quality: 0.92,
          exif: true,
        });

        if (result.canceled || result.assets.length === 0) {
          return null;
        }

        return mapAssetToCapturedImage(result.assets[0]);
      } catch (err: unknown) {
        if (err instanceof StencilApiError) {
          setError(err.message);
        } else {
          setError('Não foi possível abrir a galeria. Tente novamente.');
        }
        return null;
      } finally {
        setCapturing(false);
      }
    }, []);

  return {
    capturing,
    error,
    clearError,
    takePhoto,
    pickFromGallery,
  };
}
