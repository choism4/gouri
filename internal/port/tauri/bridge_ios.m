//go:build ios && cgo

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

#import <UIKit/UIKit.h>
#include "_cgo_export.h"

// Match Swift Int, Bool and UInt64 rather than relying on register extension.
typedef void (*Reply)(intptr_t, _Bool, const char *);
typedef void (*ChannelData)(uint64_t, const char *);
#define OPTIONAL __attribute__((weak_import))
extern id string_from_bytes(const char *, intptr_t) OPTIONAL;
extern void run_plugin_command(intptr_t,id,id,id,Reply,ChannelData) OPTIONAL;
extern void register_plugin(id,id,id,id) OPTIONAL;
extern void on_webview_created(id,id) OPTIONAL;
extern void log_stdout(void) OPTIONAL;

static void reply(intptr_t id, _Bool ok, const char *data) {
    GouriPluginReply(id, ok, (char *)data);
}
static void channelData(uint64_t id, const char *data) {
    GouriChannelData(id, (char *)data);
}
void *gouri_sr_string(const char *s, intptr_t n) {
    if (!string_from_bytes) return NULL;
    @autoreleasepool { return [string_from_bytes(s,n) retain]; }
}
void gouri_sr_release(void *s) { [(id)s release]; }
int gouri_has_register(void) { return register_plugin != NULL; }
void gouri_register_plugin(void *name, uintptr_t plugin, void *config, uintptr_t view) {
    @autoreleasepool { register_plugin((id)name,(id)plugin,(id)config,(id)view); }
}
int gouri_run_plugin(int32_t call, void *name, void *command, void *payload) {
    if (!run_plugin_command) return 0;
    @autoreleasepool { run_plugin_command(call,(id)name,(id)command,(id)payload,reply,channelData); }
    return 1;
}
int gouri_webview_created(uintptr_t view, uintptr_t controller) {
    if (!on_webview_created) return 0;
    @autoreleasepool { on_webview_created((id)view,(id)controller); }
    return 1;
}
int gouri_plugin_log(void) {
    if (!log_stdout) return 0;
    log_stdout();
    return 1;
}
int gouri_multiple_scenes(void) {
    return UIApplication.sharedApplication.supportsMultipleScenes;
}
