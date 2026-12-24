//go:build android && cgo

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Android JNI exports for org.example.baseline (exact symbol set required by
// taurimacros.AndroidBindingExports("org_example", "baseline")).
// Never retain JNIEnv or local references past a native callback frame.
#include <android/looper.h>
#include <jni.h>
#include <stdint.h>
#include "_cgo_export.h"

#define BASELINE_RUST(method) Java_org_example_baseline_Rust_##method
#define BASELINE_CHROME(method) Java_org_example_baseline_RustWebChromeClient_##method
#define ARG(x) ((uintptr_t)(x))
#define WEB_CALL(op, a, b, d, n) SampleWebBinding(e, #op, ARG(key), ARG(a), ARG(b), ARG(d), n)

static void dispatch(JNIEnv *env, char *method, jobject value, int focus) {
    int status = SampleDispatch(env, method, (uintptr_t)value, focus);
    if (status && !(*env)->ExceptionCheck(env)) {
        jclass error = (*env)->FindClass(env, "java/lang/IllegalStateException");
        if (error) {
            (*env)->ThrowNew(env, error, status == -2 ? "Go callback panic" : "JNI call failed");
        }
    }
}

#define EMPTY(method) JNIEXPORT void JNICALL BASELINE_RUST(method)(JNIEnv *e, jclass c) { dispatch(e, #method, NULL, 0); }
#define OBJECT(method) JNIEXPORT void JNICALL BASELINE_RUST(method)(JNIEnv *e, jclass c, jobject a) { dispatch(e, #method, a, 0); }

// tao 0.37.3 android_binding! (10 exports)
EMPTY(onFirstActivityCreate)
OBJECT(onCreate)
OBJECT(onStart)
OBJECT(onResume)
OBJECT(onPause)
OBJECT(onStop)
OBJECT(onDestroy)
OBJECT(onNewIntent)
EMPTY(onLowMemory)
JNIEXPORT void JNICALL BASELINE_RUST(onWindowFocusChanged)(JNIEnv *e, jclass c, jobject a, jboolean focus) {
    dispatch(e, "onWindowFocusChanged", a, focus);
}

// wry 0.57.4 android_binding! (12 exports)
EMPTY(onFirstActivityCreateWry)
JNIEXPORT void JNICALL BASELINE_RUST(onWebviewDestroy)(JNIEnv *e, jclass c, jobject a, jstring id) {
    if (SampleWebDestroy(e, (uintptr_t)a, (uintptr_t)id) && !(*e)->ExceptionCheck(e)) {
        jclass error = (*e)->FindClass(e, "java/lang/IllegalStateException");
        if (error) {
            (*e)->ThrowNew(e, error, "webview destroy failed");
        }
    }
}

#define NOTICE(fn) JNIEXPORT void JNICALL BASELINE_RUST(fn)(JNIEnv *e, jclass c, jstring key, jstring text) { WEB_CALL(fn, text, 0, 0, 0); }
NOTICE(onPageLoading)
NOTICE(onPageLoaded)
NOTICE(handleReceivedTitle)

JNIEXPORT jobject JNICALL BASELINE_RUST(handleRequest)(JNIEnv *e, jclass c, jstring key, jobject req, jboolean start) {
    return (jobject)WEB_CALL(handleRequest, req, 0, 0, start);
}
JNIEXPORT jboolean JNICALL BASELINE_RUST(shouldOverride)(JNIEnv *e, jclass c, jstring key, jstring url) {
    return WEB_CALL(shouldOverride, url, 0, 0, 0);
}
JNIEXPORT void JNICALL BASELINE_RUST(onEval)(JNIEnv *e, jclass c, jstring key, jint id, jstring result) {
    WEB_CALL(onEval, result, 0, 0, id);
}
JNIEXPORT void JNICALL BASELINE_RUST(ipc)(JNIEnv *e, jclass c, jstring key, jstring url, jstring message, jstring origin, jboolean main) {
    WEB_CALL(ipc, url, message, origin, main);
}
JNIEXPORT jstring JNICALL BASELINE_RUST(assetLoaderDomain)(JNIEnv *e, jclass c, jstring key) {
    return (jstring)WEB_CALL(assetLoaderDomain, 0, 0, 0, 0);
}
JNIEXPORT jint JNICALL BASELINE_CHROME(onPermissionRequestNative)(JNIEnv *e, jobject self, jstring key, jstring resource) {
    return WEB_CALL(permission, resource, 0, 0, 0);
}
JNIEXPORT jboolean JNICALL BASELINE_CHROME(onGeolocationPermissionRequestNative)(JNIEnv *e, jobject self, jstring key, jstring origin) {
    return WEB_CALL(geolocation, origin, 0, 0, 0);
}

static int sampleWebReadyCB(int fd, int events, void *data) {
    return SampleWebReady() == 0;
}

int registerSampleWebPipe(int fd) {
    ALooper *loop = ALooper_forThread();
    return loop ? ALooper_addFd(loop, fd, ALOOPER_POLL_CALLBACK, ALOOPER_EVENT_INPUT, sampleWebReadyCB, NULL) : -1;
}
