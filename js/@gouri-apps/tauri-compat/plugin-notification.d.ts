import type { PluginListener } from './core';

export type { PluginListener };

export type PermissionState = 'granted' | 'denied' | 'default';

export interface Attachment {
  id: string;
  url: string;
}

export interface ScheduleInterval {
  year?: number;
  month?: number;
  day?: number;
  /** 1 (Sunday) to 7 (Saturday). */
  weekday?: number;
  hour?: number;
  minute?: number;
  second?: number;
}

export declare const ScheduleEvery: {
  readonly Year: 'year';
  readonly Month: 'month';
  readonly TwoWeeks: 'twoWeeks';
  readonly Week: 'week';
  readonly Day: 'day';
  readonly Hour: 'hour';
  readonly Minute: 'minute';
  readonly Second: 'second';
};
export type ScheduleEvery = (typeof ScheduleEvery)[keyof typeof ScheduleEvery];

export declare class Schedule {
  at: { date: Date; repeating: boolean; allowWhileIdle: boolean } | undefined;
  interval: { interval: ScheduleInterval; allowWhileIdle: boolean } | undefined;
  every: { interval: ScheduleEvery; count: number; allowWhileIdle: boolean } | undefined;
  static at(date: Date, repeating?: boolean, allowWhileIdle?: boolean): Schedule;
  static interval(interval: ScheduleInterval, allowWhileIdle?: boolean): Schedule;
  static every(kind: ScheduleEvery, count: number, allowWhileIdle?: boolean): Schedule;
}

export declare enum Importance {
  None = 0,
  Min = 1,
  Low = 2,
  Default = 3,
  High = 4,
}

export declare enum Visibility {
  Secret = -1,
  Private = 0,
  Public = 1,
}

export interface Options {
  id?: number;
  channelId?: string;
  title: string;
  body?: string;
  /** Gouri extension: the subtitle line on macOS. */
  subtitle?: string;
  schedule?: Schedule;
  largeBody?: string;
  summary?: string;
  actionTypeId?: string;
  group?: string;
  groupSummary?: boolean;
  sound?: string;
  inboxLines?: string[];
  icon?: string;
  largeIcon?: string;
  iconColor?: string;
  attachments?: Attachment[];
  extra?: Record<string, unknown>;
  ongoing?: boolean;
  autoCancel?: boolean;
  silent?: boolean;
  visibility?: Visibility;
  number?: number;
  when?: number;
  usesChronometer?: boolean;
  chronometerCountDown?: boolean;
}

/** @deprecated Gouri's former name of {@link Options}. */
export type NotificationOptions = Options;

export interface Action {
  id: string;
  title: string;
  requiresAuthentication?: boolean;
  foreground?: boolean;
  destructive?: boolean;
  input?: boolean;
  inputButtonTitle?: string;
  inputPlaceholder?: string;
}

export interface ActionType {
  id: string;
  actions: Action[];
  hiddenPreviewsBodyPlaceholder?: string;
  customDismissAction?: boolean;
  allowInCarPlay?: boolean;
  hiddenPreviewsShowTitle?: boolean;
  hiddenPreviewsShowSubtitle?: boolean;
}

export interface PendingNotification {
  id: number;
  title?: string;
  body?: string;
  schedule: Schedule;
}

export interface ActiveNotification {
  id: number;
  tag?: string;
  title?: string;
  body?: string;
  group?: string;
  groupSummary: boolean;
  data: Record<string, string>;
  extra: Record<string, unknown>;
  attachments: Attachment[];
  actionTypeId?: string;
  schedule?: Schedule;
  sound?: string;
}

export interface ActionPerformed {
  actionId: string;
  inputValue: string | null;
  notification: ActiveNotification | null;
}

/** @deprecated Gouri's former name of {@link ActionPerformed}. */
export type ActionPerformedEvent = ActionPerformed;

export interface Channel {
  id: string;
  name: string;
  description?: string;
  sound?: string;
  lights?: boolean;
  lightColor?: string;
  vibration?: boolean;
  importance?: Importance;
  visibility?: Visibility;
}

export function isPermissionGranted(): Promise<boolean>;
export function requestPermission(): Promise<PermissionState>;
export function sendNotification(options: string | Options): Promise<void>;
export function registerActionTypes(types: ActionType[]): Promise<void>;
export function pending(): Promise<PendingNotification[]>;
export function cancel(notifications: number[]): Promise<void>;
export function cancelAll(): Promise<void>;
export function active(): Promise<ActiveNotification[]>;
export function removeActive(notifications: Array<{ id: number; tag?: string }>): Promise<void>;
export function removeAllActive(): Promise<void>;
export function createChannel(channel: Channel): Promise<void>;
export function removeChannel(id: string): Promise<void>;
export function channels(): Promise<Channel[]>;
export function onNotificationReceived(cb: (notification: Options) => void): Promise<PluginListener>;
export function onAction(cb: (notification: ActionPerformed) => void): Promise<PluginListener>;
