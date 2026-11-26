import { Platform } from 'react-native';
import { File as ExpoFile, Paths } from 'expo-file-system';
import { AuthSession, AuthUser } from './types';

// TODO(security): migrate token storage to expo-secure-store (Keychain/Keystore) before App Store / Play Store release.
const SESSION_FILENAME = 'otzi-session.json';

interface PersistedPayload {
  deviceId: string;
  token?: string;
  user?: AuthUser;
}

let memoryState: PersistedPayload | null = null;

function createDeviceId(): string {
  const rand = Math.random().toString(36).slice(2, 10);
  return `otzi_${Date.now().toString(36)}_${rand}`;
}

function getSessionFile(): ExpoFile | null {
  if (Platform.OS === 'web') {
    return null;
  }
  try {
    if (!Paths || !Paths.document) {
      return null;
    }
    return new ExpoFile(Paths.document, SESSION_FILENAME);
  } catch {
    return null;
  }
}

function isValidUser(raw: unknown): raw is AuthUser {
  if (!raw || typeof raw !== 'object') return false;
  const candidate = raw as Record<string, unknown>;
  return (
    typeof candidate.id === 'string' &&
    candidate.id.length > 0 &&
    typeof candidate.name === 'string' &&
    typeof candidate.email === 'string'
  );
}

function writePayload(payload: PersistedPayload): void {
  memoryState = payload;
  const file = getSessionFile();
  if (!file) return;
  try {
    file.create({ overwrite: true });
    file.write(JSON.stringify(payload));
  } catch {
    // Ignore storage write errors in restricted or test environments.
  }
}

export async function loadPersistedSession(): Promise<{
  deviceId: string;
  session: AuthSession | null;
}> {
  const file = getSessionFile();
  if (file) {
    try {
      if (file.exists) {
        const rawText = await file.text();
        const parsed = JSON.parse(rawText) as Record<string, unknown>;
        const deviceId =
          typeof parsed.deviceId === 'string' && parsed.deviceId.length >= 4
            ? parsed.deviceId
            : createDeviceId();
        const token =
          typeof parsed.token === 'string' && parsed.token.length > 0
            ? parsed.token
            : undefined;
        const user = isValidUser(parsed.user) ? parsed.user : undefined;
        const payload: PersistedPayload = {
          deviceId,
          ...(token && user ? { token, user } : {}),
        };
        memoryState = payload;
        return {
          deviceId,
          session: token && user ? { token, user } : null,
        };
      }
    } catch {
      // Corrupt or unreadable file falls back cleanly to a fresh deviceId.
    }
  }

  if (memoryState) {
    return {
      deviceId: memoryState.deviceId,
      session:
        memoryState.token && memoryState.user
          ? { token: memoryState.token, user: memoryState.user }
          : null,
    };
  }

  const initial: PersistedPayload = { deviceId: createDeviceId() };
  writePayload(initial);
  return { deviceId: initial.deviceId, session: null };
}

export async function saveAuthSession(
  session: AuthSession | null
): Promise<void> {
  const deviceId = memoryState?.deviceId || createDeviceId();
  const next: PersistedPayload = session
    ? { deviceId, token: session.token, user: session.user }
    : { deviceId };
  writePayload(next);
}

export async function getOrCreateDeviceId(): Promise<string> {
  const { deviceId } = await loadPersistedSession();
  return deviceId;
}
