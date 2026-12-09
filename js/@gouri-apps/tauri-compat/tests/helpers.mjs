// Shared helpers for the tauri-compat unit tests (tests/*.test.mjs).
import path from 'node:path';
import { fileURLToPath } from 'node:url';

/** The repository root, for tests that read files outside the package. */
export const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..', '..', '..');

/**
 * Installs a fresh mock `window` on globalThis with an EventTarget and, when
 * given, `__GOURI_INTERNALS__`, and returns it.
 */
export function installMockWindow(internals) {
  const target = new EventTarget();
  const mockWindow = {
    addEventListener: target.addEventListener.bind(target),
    removeEventListener: target.removeEventListener.bind(target),
    dispatchEvent: target.dispatchEvent.bind(target),
  };
  if (internals !== undefined) {
    mockWindow.__GOURI_INTERNALS__ = internals;
  }
  globalThis.window = mockWindow;
  return mockWindow;
}
