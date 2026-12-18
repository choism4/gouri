import { addPluginListener, invoke } from './core.js';

/**
 * Checks whether notification permission is granted.
 *
 * @returns {Promise<boolean>}
 */
export async function isPermissionGranted() {
  try {
    return Boolean(await invoke('plugin:notification|is_permission_granted'));
  } catch {
    return false;
  }
}

/**
 * Requests notification permission from the operating system.
 *
 * @returns {Promise<'granted' | 'denied' | 'default'>}
 */
export async function requestPermission() {
  try {
    const state = await invoke('plugin:notification|request_permission');
    if (state === 'granted' || state === 'denied' || state === 'default') {
      return state;
    }
    return 'default';
  } catch {
    return 'denied';
  }
}

/**
 * Sends a notification. With `schedule` it is queued and shown when due
 * (see {@link pending} and {@link cancel}); Gouri implements the schedules of
 * upstream's mobile plugins on desktop too.
 *
 * @param {string | import('./plugin-notification').Options} options
 * @returns {Promise<void>}
 */
export async function sendNotification(options) {
  const payload = typeof options === 'string' ? { title: options } : { ...(options ?? {}) };
  await invoke('plugin:notification|notify', payload);
}

/** How often a {@link Schedule.every} schedule repeats. */
export const ScheduleEvery = Object.freeze({
  Year: 'year',
  Month: 'month',
  TwoWeeks: 'twoWeeks',
  Week: 'week',
  Day: 'day',
  Hour: 'hour',
  Minute: 'minute',
  Second: 'second',
});

/** The schedule of a notification, as upstream builds it. */
export class Schedule {
  /**
   * @param {Date} date
   * @param {boolean} [repeating]
   * @param {boolean} [allowWhileIdle]
   */
  static at(date, repeating = false, allowWhileIdle = false) {
    return { at: { date, repeating, allowWhileIdle }, interval: undefined, every: undefined };
  }

  /**
   * @param {import('./plugin-notification').ScheduleInterval} interval
   * @param {boolean} [allowWhileIdle]
   */
  static interval(interval, allowWhileIdle = false) {
    return { at: undefined, interval: { interval, allowWhileIdle }, every: undefined };
  }

  /**
   * @param {string} kind
   * @param {number} count
   * @param {boolean} [allowWhileIdle]
   */
  static every(kind, count, allowWhileIdle = false) {
    return { at: undefined, interval: undefined, every: { interval: kind, count, allowWhileIdle } };
  }
}

function numericEnum(entries) {
  const e = {};
  for (const [name, value] of entries) {
    e[name] = value;
    e[value] = name;
  }
  return Object.freeze(e);
}

/** Channel importance (a TypeScript numeric enum upstream). */
export const Importance = numericEnum([
  ['None', 0],
  ['Min', 1],
  ['Low', 2],
  ['Default', 3],
  ['High', 4],
]);

/** Notification visibility (a TypeScript numeric enum upstream). */
export const Visibility = numericEnum([
  ['Secret', -1],
  ['Private', 0],
  ['Public', 1],
]);

/** @param {import('./plugin-notification').ActionType[]} types */
export async function registerActionTypes(types) {
  await invoke('plugin:notification|register_action_types', { types });
}

/** @returns {Promise<import('./plugin-notification').PendingNotification[]>} */
export async function pending() {
  return await invoke('plugin:notification|get_pending');
}

/** @param {number[]} notifications */
export async function cancel(notifications) {
  await invoke('plugin:notification|cancel', { notifications });
}

export async function cancelAll() {
  await invoke('plugin:notification|cancel');
}

/** @returns {Promise<import('./plugin-notification').ActiveNotification[]>} */
export async function active() {
  return await invoke('plugin:notification|get_active');
}

/** @param {{ id: number, tag?: string }[]} notifications */
export async function removeActive(notifications) {
  await invoke('plugin:notification|remove_active', { notifications });
}

export async function removeAllActive() {
  await invoke('plugin:notification|remove_active');
}

/** @param {import('./plugin-notification').Channel} channel */
export async function createChannel(channel) {
  await invoke('plugin:notification|create_channel', { ...channel });
}

/** @param {string} id */
export async function removeChannel(id) {
  await invoke('plugin:notification|delete_channel', { id });
}

/** @returns {Promise<import('./plugin-notification').Channel[]>} */
export async function channels() {
  return await invoke('plugin:notification|list_channels');
}

/**
 * Called with the options of each notification Gouri shows, scheduled ones
 * included.
 *
 * @param {(notification: import('./plugin-notification').Options) => void} cb
 */
export async function onNotificationReceived(cb) {
  return await addPluginListener('notification', 'notification', cb);
}

/**
 * Called with the actions the user performs on a notification, as far as
 * the platform backend reports them.
 *
 * @param {(event: import('./plugin-notification').ActionPerformed) => void} cb
 */
export async function onAction(cb) {
  return await addPluginListener('notification', 'actionPerformed', cb);
}
