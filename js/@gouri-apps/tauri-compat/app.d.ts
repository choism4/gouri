export function getVersion(): Promise<string>;

export function getName(): Promise<string>;

export function getTauriVersion(): Promise<string>;

export declare enum BundleType {
  Nsis = 'nsis',
  Msi = 'msi',
  Deb = 'deb',
  Rpm = 'rpm',
  AppImage = 'appimage',
  Pacman = 'pacman',
  App = 'app',
}

export function getIdentifier(): Promise<string>;

export function show(): Promise<void>;

export function hide(): Promise<void>;

export function setDockVisibility(visible: boolean): Promise<void>;

export function supportsMultipleWindows(): Promise<boolean>;

export function exit(code?: number): Promise<void>;
