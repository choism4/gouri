//go:build ios && cgo

// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
#pragma once
#include <stdint.h>

int gouri_main_thread(void);
uintptr_t gouri_shared_app(void);
int gouri_ui_main(int, uintptr_t, uintptr_t, uintptr_t);
uintptr_t gouri_string_alloc(void);
uintptr_t gouri_string_init(uintptr_t, const char *);
uintptr_t gouri_string_append(uintptr_t, uintptr_t);
const char *gouri_utf8(uintptr_t);
void gouri_version(long *, long *, long *);
uintptr_t gouri_default_mode(void);
uintptr_t gouri_common_modes(void);

typedef struct {
    double x, y, w, h;
} Box;
typedef struct {
    uintptr_t id;
    long phase, kind, capability;
    double x, y, force, maximum, altitude;
} TouchData;
enum {
    BeginTurn,
    MainEnd,
    EndTurn,
    Launch,
    Connect,
    Disconnect,
    Active,
    Resign,
    Foreground,
    Terminate,
    Draw,
    Layout,
    ScaleChanged,
    Key,
    Touches,
    Keyboard,
    ActivationError,
    OldSDK,
    OpenURLs
};
uintptr_t gouri_callback(int);
void gouri_invalidate(uintptr_t);
uintptr_t gouri_list(int, uintptr_t);
uintptr_t gouri_at(uintptr_t, long);
long gouri_count(uintptr_t);
const char *gouri_url(uintptr_t);
TouchData gouri_touch(uintptr_t, uintptr_t);
void gouri_Retain(uintptr_t a);
void gouri_Release(uintptr_t a);
long gouri_RetainCount(uintptr_t a);
int gouri_IsWindowScene(uintptr_t a);
const char *gouri_SceneID(uintptr_t a);
uintptr_t gouri_Scene(uintptr_t a);
int gouri_Active(uintptr_t a);
int gouri_MultipleScenes(void);
int gouri_SceneManifest(void);
void gouri_DestroySession(uintptr_t a);
void gouri_SetScene(uintptr_t a, uintptr_t b);
uintptr_t gouri_NewView(uintptr_t a, Box b);
int gouri_GPU(uintptr_t a);
uintptr_t gouri_NewController(void);
uintptr_t gouri_NewWindow(Box a);
void gouri_SetView(uintptr_t a, uintptr_t b);
void gouri_SetRoot(uintptr_t a, uintptr_t b);
void gouri_SetScreen(uintptr_t a, uintptr_t b);
uintptr_t gouri_Screen(uintptr_t a);
void gouri_MakeKey(uintptr_t a);
void gouri_SetHidden(uintptr_t a, int b);
int gouri_Hidden(uintptr_t a);
void gouri_Display(uintptr_t a);
void gouri_SetScale(uintptr_t a, double b);
double gouri_Scale(uintptr_t a);
double gouri_ScreenScale(uintptr_t a);
Box gouri_Bounds(uintptr_t a);
Box gouri_Frame(uintptr_t a);
void gouri_SetFrame(uintptr_t a, Box b);
void gouri_SetBounds(uintptr_t a, Box b);
Box gouri_Convert(uintptr_t a, uintptr_t b, Box c, int d);
Box gouri_Insets(uintptr_t a);
Box gouri_StatusFrame(void);
void gouri_SetBadge(int32_t a);
uintptr_t gouri_MainScreen(void);
uintptr_t gouri_Mirrored(uintptr_t a);
Box gouri_NativeBounds(uintptr_t a);
double gouri_NativeScale(uintptr_t a);
uintptr_t gouri_Preferred(uintptr_t a);
Box gouri_ModeSize(uintptr_t a);
long gouri_FPS(uintptr_t a);
void gouri_SetMode(uintptr_t a, uintptr_t b);
void gouri_DisableOverscan(uintptr_t a);
void gouri_Activate(uintptr_t a, uintptr_t b, int c);
void gouri_SetProperty(uintptr_t a, int b, unsigned long c);
void gouri_RegisterDelegates(void);
Box gouri_keyboard(uintptr_t);
