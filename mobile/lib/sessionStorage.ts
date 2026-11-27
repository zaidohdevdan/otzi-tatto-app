import { Platform } from 'react-native';
import { File as ExpoFile, Paths } from 'expo-file-system';
import { AuthSession, AuthUser } from './types';

const SESSION_FILENAME = 'otzi-session.json';
const SECURE_SESSION_KEY = 'otzi_auth_session_v1';

interface PersistedPayload {
  deviceId: string;
  token?: string;
  user?: AuthUser;
}

interface SecureStoreModule {
  getItemAsync(key: string): Promise<string | null>;
  setItemAsync(key: string, value: string): Promise<void>;
  deleteItemAsync(key: string): Promise<void>;
}

let memoryState: PersistedPayload | null = null;

async function getSecureStore(): Promise<SecureStoreModule | null> {
  if (Platform.OS !== 'ios' && Platform.OS !== 'android') {
    return null;
  }
  const hook = (globalThis as { __OTZI_SECURE_STORE__?: SecureStoreModule })
    .__OTZI_SECURE_STORE__;
  if (hook) {
    return hook;
  }
  try {
    const pkgName = 'expo-secure-store';
    const mod = (await import(pkgName)) as Partial<SecureStoreModule> & {
      default?: Partial<SecureStoreModule>;
    };
    const candidate = mod.default ?? mod;
    if (
      candidate &&
      typeof candidate.getItemAsync === 'function' &&
      typeof candidate.setItemAsync === 'function' &&
      typeof candidate.deleteItemAsync === 'function'
    ) {
      return candidate as SecureStoreModule;
    }
    return null;
  } catch {
    return null;
  }
}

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

function writeFilePayload(payload: PersistedPayload): void {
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
  let deviceId: string | undefined;
  let token: string | undefined;
  let user: AuthUser | undefined;

  const secureStore = await getSecureStore();
  if (secureStore) {
    try {
      const secureRaw = await secureStore.getItemAsync(SECURE_SESSION_KEY);
      if (secureRaw) {
        const parsed = JSON.parse(secureRaw) as Record<string, unknown>;
        if (typeof parsed.token === 'string' && parsed.token.length > 0) {
          token = parsed.token;
        }
        if (isValidUser(parsed.user)) {
          user = parsed.user;
        }
      }
    } catch {
      // Ignore unreadable secure store entry.
    }
  }

  const file = getSessionFile();
  if (file) {
    try {
      if (file.exists) {
        const rawText = await file.text();
        const parsed = JSON.parse(rawText) as Record<string, unknown>;
        if (
          typeof parsed.deviceId === 'string' &&
          parsed.deviceId.length >= 4
        ) {
          deviceId = parsed.deviceId;
        }
        if (
          !token &&
          typeof parsed.token === 'string' &&
          parsed.token.length > 0
        ) {
          token = parsed.token;
        }
        if (!user && isValidUser(parsed.user)) {
          user = parsed.user;
        }
      }
    } catch {
      // Corrupt or unreadable file falls back cleanly.
    }
  }

  if (deviceId || (token && user)) {
    const resolvedDeviceId = deviceId || createDeviceId();
    const validSession = token && user ? { token, user } : null;
    memoryState = {
      deviceId: resolvedDeviceId,
      ...(validSession ?? {}),
    };
    return {
      deviceId: resolvedDeviceId,
      session: validSession,
    };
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
  writeFilePayload(initial);
  return { deviceId: initial.deviceId, session: null };
}

export async function saveAuthSession(
  session: AuthSession | null
): Promise<void> {
  const deviceId = memoryState?.deviceId || createDeviceId();
  const secureStore = await getSecureStore();
  if (secureStore) {
    try {
      if (session) {
        await secureStore.setItemAsync(
          SECURE_SESSION_KEY,
          JSON.stringify(session)
        );
        // Keep only non-sensitive deviceId in plain file when Keychain/Keystore is available.
        writeFilePayload({ deviceId });
        memoryState = { deviceId, token: session.token, user: session.user };
        return;
      }
      await secureStore.deleteItemAsync(SECURE_SESSION_KEY);
    } catch {
      // Fall back to file/memory storage if secure-store fails at runtime.
    }
  }

  const next: PersistedPayload = session
    ? { deviceId, token: session.token, user: session.user }
    : { deviceId };
  writeFilePayload(next);
}

export async function getOrCreateDeviceId(): Promise<string> {
  const { deviceId } = await loadPersistedSession();
  return deviceId;
}
