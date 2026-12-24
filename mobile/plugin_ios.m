//go:build ios && cgo

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

#import <UIKit/UIKit.h>
#include "_cgo_export.h"

// Match Swift Int, Bool and UInt64 rather than relying on register extension.
typedef void (*Reply)(intptr_t, _Bool, const char *);
typedef void (*ChannelData)(uint64_t, const char *);
// The minimal host only links log_stdout. A plugin host exports these
// additional Swift entry points from Tauri and SwiftRs (see PLUGINS.md).
#include <dlfcn.h>
typedef id (*MakeString)(const char *, intptr_t);
typedef void (*Command)(intptr_t,id,id,id,Reply,ChannelData);
typedef void (*Register)(id,id,id,id);
typedef void (*Created)(id,id);
extern void log_stdout(void);

static void reply(intptr_t id, _Bool ok, const char *data) {
    GouriPluginReply(id, ok, (char *)data);
}
static void channelData(uint64_t id, const char *data) {
    GouriChannelData(id, (char *)data);
}
void *gouri_sr_string(const char *s, intptr_t n) {
    MakeString string_from_bytes = (MakeString)dlsym(RTLD_DEFAULT, "string_from_bytes");
    if (!string_from_bytes) return NULL;
    @autoreleasepool { return [string_from_bytes(s,n) retain]; }
}
void gouri_sr_release(void *s) { [(id)s release]; }
int gouri_has_register(void) { return dlsym(RTLD_DEFAULT, "register_plugin") != NULL; }
void gouri_register_plugin(void *name, uintptr_t plugin, void *config, uintptr_t view) {
    Register register_plugin = (Register)dlsym(RTLD_DEFAULT, "register_plugin");
    if (!register_plugin) return;
    @autoreleasepool { register_plugin((id)name,(id)plugin,(id)config,(id)view); }
}
int gouri_run_plugin(int32_t call, void *name, void *command, void *payload) {
    Command run_plugin_command = (Command)dlsym(RTLD_DEFAULT, "run_plugin_command");
    if (!run_plugin_command) return 0;
    @autoreleasepool { run_plugin_command(call,(id)name,(id)command,(id)payload,reply,channelData); }
    return 1;
}
int gouri_webview_created(uintptr_t view, uintptr_t controller) {
    Created on_webview_created = (Created)dlsym(RTLD_DEFAULT, "on_webview_created");
    if (!on_webview_created) return 0;
    @autoreleasepool { on_webview_created((id)view,(id)controller); }
    return 1;
}
int gouri_plugin_log(void) {
    log_stdout();
    return 1;
}
int gouri_multiple_scenes(void) {
    return UIApplication.sharedApplication.supportsMultipleScenes;
}
