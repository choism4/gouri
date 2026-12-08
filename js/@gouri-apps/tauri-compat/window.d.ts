import type { Event, EventCallback, EventName, EventTarget, UnlistenFn } from './event.js';
import type { DragDropEvent } from './webview.js';

export type Theme = 'light' | 'dark';

export type ResizeDirection =
  | 'East' | 'North' | 'NorthEast' | 'NorthWest' | 'South' | 'SouthEast' | 'SouthWest' | 'West';

export type CursorIcon =
  | 'default' | 'crosshair' | 'hand' | 'arrow' | 'move' | 'text' | 'wait' | 'help' | 'progress'
  | 'notAllowed' | 'contextMenu' | 'cell' | 'verticalText' | 'alias' | 'copy' | 'noDrop'
  | 'grab' | 'grabbing' | 'allScroll' | 'zoomIn' | 'zoomOut'
  | 'eResize' | 'nResize' | 'neResize' | 'nwResize' | 'sResize' | 'seResize' | 'swResize' | 'wResize'
  | 'ewResize' | 'nsResize' | 'neswResize' | 'nwseResize' | 'colResize' | 'rowResize';

export interface WindowOptions {
  title?: string;
  width?: number;
  height?: number;
  minWidth?: number;
  minHeight?: number;
  x?: number;
  y?: number;
  center?: boolean;
  resizable?: boolean;
  fullscreen?: boolean;
  focus?: boolean;
  transparent?: boolean;
  decorations?: boolean;
  alwaysOnTop?: boolean;
  visible?: boolean;
  theme?: Theme;
  titleBarStyle?: string;
  hiddenTitle?: boolean;
  url?: string;
  [key: string]: unknown;
}

declare global {
  interface Window {
    __GOURI_WINDOW_LABEL__?: string;
  }
}

export interface ScaleFactorChanged {
  scaleFactor: number;
  size: PhysicalSize;
}

export declare class CloseRequestedEvent {
  event: EventName;
  id: number;
  constructor(event: Event<unknown>);
  preventDefault(): void;
  isPreventDefault(): boolean;
}

export { LogicalPosition, LogicalSize, PhysicalPosition, PhysicalSize } from './dpi';
import type { LogicalPosition, LogicalSize, PhysicalPosition, PhysicalSize, Size, Position } from './dpi';

export type PositionInput = PhysicalPosition | LogicalPosition | Position;
export type SizeInput = PhysicalSize | LogicalSize | Size;

export interface WindowSizeConstraints {
  minWidth?: number;
  minHeight?: number;
  maxWidth?: number;
  maxHeight?: number;
}

export declare class Window {
  readonly label: string;
  constructor(label: string, options?: WindowOptions);
  static getByLabel(label: string): Promise<Window | null>;
  static getCurrent(): Window;
  static getAll(): Promise<Window[]>;
  static getFocusedWindow(): Promise<Window | null>;
  _handleTauriEvent<T>(event: string, handler: EventCallback<T>): boolean;
  listen<T = unknown>(event: EventName, handler: EventCallback<T>): Promise<UnlistenFn>;
  once<T = unknown>(event: EventName, handler: EventCallback<T>): Promise<UnlistenFn>;
  emit(event: EventName, payload?: unknown): Promise<void>;
  emitTo(target: EventTarget | string, event: EventName, payload?: unknown): Promise<void>;
  title(): Promise<string>;
  setTitle(title: string): Promise<void>;
  show(): Promise<void>;
  hide(): Promise<void>;
  close(): Promise<void>;
  destroy(): Promise<void>;
  minimize(): Promise<void>;
  unminimize(): Promise<void>;
  maximize(): Promise<void>;
  unmaximize(): Promise<void>;
  toggleMaximize(): Promise<void>;
  isVisible(): Promise<boolean>;
  isMinimized(): Promise<boolean>;
  isMaximized(): Promise<boolean>;
  isFullscreen(): Promise<boolean>;
  isFocused(): Promise<boolean>;
  setFullscreen(fullscreen: boolean): Promise<void>;
  setFocus(): Promise<void>;
  setSize(size: SizeInput): Promise<void>;
  setMinSize(size: SizeInput | null | undefined): Promise<void>;
  setMaxSize(size: SizeInput | null | undefined): Promise<void>;
  setSizeConstraints(constraints: WindowSizeConstraints | null | undefined): Promise<void>;
  setPosition(position: PositionInput): Promise<void>;
  center(): Promise<void>;
  outerPosition(): Promise<PhysicalPosition>;
  innerPosition(): Promise<PhysicalPosition>;
  outerSize(): Promise<PhysicalSize>;
  innerSize(): Promise<PhysicalSize>;
  scaleFactor(): Promise<number>;
  theme(): Promise<Theme | null>;
  setTheme(theme?: Theme | null): Promise<void>;
  setResizable(resizable: boolean): Promise<void>;
  isResizable(): Promise<boolean>;
  isDecorated(): Promise<boolean>;
  isAlwaysOnTop(): Promise<boolean>;
  isMaximizable(): Promise<boolean>;
  isMinimizable(): Promise<boolean>;
  isClosable(): Promise<boolean>;
  setMaximizable(maximizable: boolean): Promise<void>;
  setMinimizable(minimizable: boolean): Promise<void>;
  setClosable(closable: boolean): Promise<void>;
  isEnabled(): Promise<boolean>;
  setEnabled(enabled: boolean): Promise<void>;
  setFocusable(focusable: boolean): Promise<void>;
  setAlwaysOnBottom(alwaysOnBottom: boolean): Promise<void>;
  setCursorGrab(grab: boolean): Promise<void>;
  setCursorVisible(visible: boolean): Promise<void>;
  setCursorIcon(icon: CursorIcon): Promise<void>;
  setCursorPosition(position: PositionInput): Promise<void>;
  setIgnoreCursorEvents(ignore: boolean): Promise<void>;
  setContentProtected(protected_: boolean): Promise<void>;
  setSkipTaskbar(skip: boolean): Promise<void>;
  setVisibleOnAllWorkspaces(visible: boolean): Promise<void>;
  setAlwaysOnTop(alwaysOnTop: boolean): Promise<void>;
  setDecorations(decorations: boolean): Promise<void>;
  requestUserAttention(requestType: UserAttentionType | null): Promise<void>;
  startDragging(): Promise<void>;
  startResizeDragging(direction: ResizeDirection): Promise<void>;
  onMoved(handler: EventCallback<PhysicalPosition>): Promise<UnlistenFn>;
  onResized(handler: EventCallback<PhysicalSize>): Promise<UnlistenFn>;
  onCloseRequested(handler: (event: CloseRequestedEvent) => void | Promise<void>): Promise<UnlistenFn>;
  onFocusChanged(handler: EventCallback<boolean>): Promise<UnlistenFn>;
  onScaleChanged(handler: EventCallback<ScaleFactorChanged>): Promise<UnlistenFn>;
  onThemeChanged(handler: EventCallback<Theme>): Promise<UnlistenFn>;
  onDragDropEvent(handler: EventCallback<DragDropEvent>): Promise<UnlistenFn>;
}

export function getCurrentWindow(): Window;
export function getAllWindows(): Promise<Window[]>;
export function cursorPosition(): Promise<PhysicalPosition>;
export interface Monitor {
  name: string | null;
  size: PhysicalSize;
  position: PhysicalPosition;
  workArea: { position: PhysicalPosition; size: PhysicalSize };
  scaleFactor: number;
}
export function currentMonitor(): Promise<Monitor | null>;
export function primaryMonitor(): Promise<Monitor | null>;
export function monitorFromPoint(x: number, y: number): Promise<Monitor | null>;
export function availableMonitors(): Promise<Monitor[]>;

export declare enum UserAttentionType {
  Critical = 1,
  Informational = 2,
}
export declare enum ProgressBarStatus {
  None = 'none',
  Normal = 'normal',
  Indeterminate = 'indeterminate',
  Paused = 'paused',
  Error = 'error',
}
export declare enum Effect {
  AppearanceBased = 'appearanceBased',
  Light = 'light',
  Dark = 'dark',
  MediumLight = 'mediumLight',
  UltraDark = 'ultraDark',
  Titlebar = 'titlebar',
  Selection = 'selection',
  Menu = 'menu',
  Popover = 'popover',
  Sidebar = 'sidebar',
  HeaderView = 'headerView',
  Sheet = 'sheet',
  WindowBackground = 'windowBackground',
  HudWindow = 'hudWindow',
  FullScreenUI = 'fullScreenUI',
  Tooltip = 'tooltip',
  ContentBackground = 'contentBackground',
  UnderWindowBackground = 'underWindowBackground',
  UnderPageBackground = 'underPageBackground',
  LiquidGlassRegular = 'liquidGlassRegular',
  LiquidGlassClear = 'liquidGlassClear',
  Mica = 'mica',
  Blur = 'blur',
  Acrylic = 'acrylic',
  Tabbed = 'tabbed',
  TabbedDark = 'tabbedDark',
  TabbedLight = 'tabbedLight',
}
export declare enum EffectState {
  FollowsWindowActiveState = 'followsWindowActiveState',
  Active = 'active',
  Inactive = 'inactive',
}
