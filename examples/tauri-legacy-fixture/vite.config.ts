import { defineConfig } from "vite";
import path from "node:path";

const tauriCompatRoot = path.resolve(__dirname, "../../js/@gouri-apps/tauri-compat");

// Zero-rewrite Tauri-to-Gouri alias configuration.
// Frontend code keeps importing from "@tauri-apps/api/*" and "@tauri-apps/plugin-*" unchanged.
export default defineConfig({
  resolve: {
    alias: {
      "@tauri-apps/api/core": path.join(tauriCompatRoot, "core.js"),
      "@tauri-apps/api/event": path.join(tauriCompatRoot, "event.js"),
      "@tauri-apps/api": path.join(tauriCompatRoot, "index.js"),
      "@tauri-apps/plugin-dialog": path.join(tauriCompatRoot, "plugin-dialog.js"),
      "@tauri-apps/plugin-fs": path.join(tauriCompatRoot, "plugin-fs.js"),
      "@tauri-apps/plugin-clipboard-manager": path.join(tauriCompatRoot, "plugin-clipboard.js"),
      "@tauri-apps/plugin-clipboard": path.join(tauriCompatRoot, "plugin-clipboard.js"),
    },
  },
});
