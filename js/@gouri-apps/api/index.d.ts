export type InvokeArgs =
  | Record<string, unknown>
  | unknown[]
  | string
  | number
  | boolean
  | null;

export interface Event<T = unknown> {
  event: string;
  payload: T;
}

export type EventCallback<T = unknown> = (event: Event<T>) => void;

export type UnlistenFn = () => void;

export type BinaryParams = Record<
  string,
  string | number | boolean | null | undefined
>;

export interface InvokeResponse<T = unknown> {
  id: string;
  ok: boolean;
  data?: T;
  error?: string;
}

export interface GouriInternals {
  binaryBase: string;
  invoke<T = unknown>(
    cmd: string,
    args?: unknown,
    options?: GouriInvokeOptions
  ): Promise<T>;
  resolve<T = unknown>(resp: InvokeResponse<T>): void;
  listen<T = unknown>(
    event: string,
    handler: EventCallback<T>
  ): Promise<UnlistenFn>;
  emit<T = unknown>(event: string, payload?: T): Promise<void>;
  emitTo<T = unknown>(
    target: string | { label: string },
    event: string,
    payload?: T
  ): Promise<void>;
  currentWindowLabel(): string;
  fetchBinary(name: string, params?: BinaryParams): Promise<ArrayBuffer>;
  invokeBinary(name: string, params?: BinaryParams): Promise<ArrayBuffer>;
}

declare global {
  interface GouriCommands {}

  interface GouriInvokeOptions {
    headers?: Headers | string[][] | Record<string, string>;
    signal?: AbortSignal;
  }

  // A written T is taken as the result, as with Tauri's invoke; the command name is still checked.
  interface GouriInvoke {
    <
      T = [keyof GouriCommands] extends [never] ? unknown : never,
      K extends [keyof GouriCommands] extends [never]
        ? string
        : keyof GouriCommands = [keyof GouriCommands] extends [never]
        ? string
        : keyof GouriCommands
    >(
      cmd: K,
      ...args: [keyof GouriCommands] extends [never]
        ? [args?: unknown, options?: GouriInvokeOptions]
        : K extends keyof GouriCommands
          ? [unknown] extends [GouriCommands[K]["args"]]
            ? [args?: unknown, options?: GouriInvokeOptions]
            : [void] extends [GouriCommands[K]["args"]]
              ? [
                  args?: undefined | Record<string, never>,
                  options?: GouriInvokeOptions
                ]
              : [args: GouriCommands[K]["args"], options?: GouriInvokeOptions]
          : never
    ): Promise<
      [keyof GouriCommands] extends [never]
        ? T
        : [T] extends [never]
          ? K extends keyof GouriCommands
            ? GouriCommands[K]["result"]
            : never
          : [T][T extends any ? 0 : never]
    >;
  }

  interface GouriGlobal {
    invoke: GouriInvoke;
    listen<T = unknown>(
      event: string,
      handler: (event: { event: string; payload: T }) => void
    ): Promise<() => void>;
    emit<T = unknown>(event: string, payload?: T): Promise<void>;
    emitTo<T = unknown>(
      target: string | { label: string },
      event: string,
      payload?: T
    ): Promise<void>;
    currentWindowLabel(): string;
    fetchBinary(
      name: string,
      params?: Record<string, string | number | boolean | null | undefined>
    ): Promise<ArrayBuffer>;
    invokeBinary(
      name: string,
      params?: Record<string, string | number | boolean | null | undefined>
    ): Promise<ArrayBuffer>;
  }

  interface Window {
    __GOURI_INTERNALS__?: GouriInternals;
    __GOURI__: GouriGlobal;
  }
}

export type { GouriGlobal, GouriInvoke, GouriInvokeOptions, GouriCommands };

export const invoke: GouriInvoke;

export function listen<T = unknown>(
  event: string,
  handler: EventCallback<T>
): Promise<UnlistenFn>;

export function emit<T = unknown>(event: string, payload?: T): Promise<void>;

export function fetchBinary(
  name: string,
  params?: BinaryParams
): Promise<ArrayBuffer>;

export function invokeBinary(
  name: string,
  params?: BinaryParams
): Promise<ArrayBuffer>;
