import type { Menu, Submenu } from './menu.js';

export type TrayIconEvent = {
  id: string;
  type: 'Click' | 'DoubleClick' | 'Enter' | 'Move' | 'Leave';
  button?: 'Left' | 'Right' | 'Middle';
  buttonState?: 'Up' | 'Down';
  /** Cursor position in physical pixels (top-left screen origin). */
  position?: { x: number; y: number };
  /** Tray icon bounds in physical pixels (top-left screen origin). */
  rect?: { position: { x: number; y: number }; size: { width: number; height: number } };
};

export interface TrayIconOptions {
  id?: string;
  title?: string;
  tooltip?: string;
  icon?: string | Uint8Array | ArrayBuffer | number[];
  iconAsTemplate?: boolean;
  menu?: Menu | Submenu;
  /** @deprecated use showMenuOnLeftClick */
  menuOnLeftClick?: boolean;
  showMenuOnLeftClick?: boolean;
  visible?: boolean;
  action?: (event: TrayIconEvent) => void;
}

export declare class TrayIcon {
  readonly rid: number;
  readonly id: string;
  constructor(rid: number, id: string);
  static new(options?: TrayIconOptions): Promise<TrayIcon>;
  static getById(id: string): Promise<TrayIcon | null>;
  static removeById(id: string): Promise<void>;
  setIcon(icon: string | Uint8Array | ArrayBuffer | number[] | null): Promise<void>;
  setTooltip(tooltip: string | null): Promise<void>;
  setTitle(title: string | null): Promise<void>;
  setMenu(menu: Menu | Submenu | null): Promise<void>;
  setVisible(visible: boolean): Promise<void>;
  setIconAsTemplate(asTemplate: boolean): Promise<void>;
  setShowMenuOnLeftClick(onLeft: boolean): Promise<void>;
  /** @deprecated use setShowMenuOnLeftClick */
  setMenuOnLeftClick(onLeft: boolean): Promise<void>;
  close(): Promise<void>;
}
