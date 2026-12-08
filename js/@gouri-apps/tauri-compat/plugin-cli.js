import { invoke } from './core.js';

/**
 * `@tauri-apps/plugin-cli` for Gouri: the Go backend parses the process
 * arguments against plugins.cli.
 *
 * @returns {Promise<import('./plugin-cli.js').CliMatches>}
 */
export async function getMatches() {
  return await invoke('plugin:cli|cli_matches');
}
