// Android-only adapter for the ASCII fixture. Never retain JNIEnv or local refs.
#include <jni.h>
#include <stdlib.h>
#include "_cgo_export.h"

JNIEXPORT jstring JNICALL Java_org_example_probe_MainActivity_probe(
    JNIEnv *env, jobject self, jstring input) {
    const char *bytes = (*env)->GetStringUTFChars(env, input, NULL);
    if (!bytes) return NULL;
    char *reply = Probe((char *)bytes);
    (*env)->ReleaseStringUTFChars(env, input, bytes);
    jstring result = (*env)->NewStringUTF(env, reply);
    free(reply);
    return result;
}

// NDK supplies the calling convention. The build sets the rendered package prefix.
#include <pthread.h>
#define NAME_(prefix, method) prefix##_##method
#define NAME(prefix, method) NAME_(prefix, method)
#define ENTRY(method) JNIEXPORT void JNICALL NAME(JNI_PREFIX, method)
static void dispatch(JNIEnv *env, char *method, jobject value, int focus) {
    int status = Dispatch(env, method, (uintptr_t)value, focus);
    if (status && !(*env)->ExceptionCheck(env)) {
        jclass error = (*env)->FindClass(env, "java/lang/IllegalStateException");
        if (error) (*env)->ThrowNew(env, error, status == -2 ? "Go callback panic" : "JNI call failed");
    }
}
#define EMPTY(method) ENTRY(method)(JNIEnv *e, jclass c) { dispatch(e,#method,NULL,0); }
#define OBJECT(method) ENTRY(method)(JNIEnv *e, jclass c, jobject a) { dispatch(e,#method,a,0); }
EMPTY(onFirstActivityCreate)
OBJECT(onCreate)
OBJECT(onStart)
OBJECT(onResume)
OBJECT(onPause)
OBJECT(onStop)
OBJECT(onDestroy)
OBJECT(onNewIntent)
EMPTY(onLowMemory)
ENTRY(onWindowFocusChanged)(JNIEnv *e, jclass c, jobject a, jboolean focus) {
    dispatch(e,"onWindowFocusChanged",a,focus);
}

// Fixture-only foreign-thread checks.
EMPTY(testPanic)
EMPTY(testReleased)
OBJECT(testThread)
OBJECT(testCreate)
static void *worker(void *vm) { return (void *)(intptr_t)ExerciseWorker(vm); }
int exerciseThread(JavaVM *vm) {
    pthread_t thread;
    void *result = NULL;
    if (pthread_create(&thread, NULL, worker, vm)) return -1;
    if (pthread_join(thread, &result)) return -1;
    return (int)(intptr_t)result;
}

// K1 fixture in a separate package so the standalone A1 probes still run.
#undef ENTRY
#define ENTRY(method) JNIEXPORT void JNICALL NAME(Java_org_example_probe_a3_Rust, method)
EMPTY(onFirstActivityCreate)
OBJECT(onCreate)
OBJECT(onStart)
OBJECT(onResume)
OBJECT(onPause)
OBJECT(onStop)
OBJECT(onDestroy)
OBJECT(onNewIntent)
EMPTY(onLowMemory)
ENTRY(onWindowFocusChanged)(JNIEnv *e, jclass c, jobject a, jboolean focus) {
    dispatch(e,"onWindowFocusChanged",a,focus);
}
EMPTY(onFirstActivityCreateWry)
ENTRY(onWebviewDestroy)(JNIEnv *e,jclass c,jobject a,jstring id) {
    if (WebDestroy(e,(uintptr_t)a,(uintptr_t)id)) (*e)->ThrowNew(e,(*e)->FindClass(e,"java/lang/IllegalStateException"),"webview destroy failed");
}
JNIEXPORT void JNICALL Java_org_example_probe_a3_ProbeActivity_buildView(JNIEnv *e,jobject a) {
    dispatch(e,"buildView",a,0);
}
// A4 test doubles. No navigation policy, request handling or IPC.
#define STUB(name) ENTRY(name)(JNIEnv *e,jclass c,jstring id,jstring text) {}
STUB(onPageLoading)
STUB(onPageLoaded)
STUB(handleReceivedTitle)
ENTRY(onEval)(JNIEnv *e,jclass c,jstring id,jint i,jstring result) {}
ENTRY(ipc)(JNIEnv *e,jclass c,jstring id,jstring url,jstring message) {}
JNIEXPORT jstring JNICALL Java_org_example_probe_a3_Rust_assetLoaderDomain(JNIEnv *e,jclass c,jstring id){return NULL;}
JNIEXPORT jobject JNICALL Java_org_example_probe_a3_Rust_handleRequest(JNIEnv *e,jclass c,jstring id,jobject req,jboolean enabled){return NULL;}
JNIEXPORT jboolean JNICALL Java_org_example_probe_a3_Rust_shouldOverride(JNIEnv *e,jclass c,jstring id,jstring url){return JNI_FALSE;}

#include <android/looper.h>
static int webReady(int fd,int events,void *data) {return WebReady()==0;}
int registerWeb(int fd) {
    ALooper *loop=ALooper_forThread();
    return loop?ALooper_addFd(loop,fd,ALOOPER_POLL_CALLBACK,ALOOPER_EVENT_INPUT,webReady,NULL):-1;
}
// Deny permissions in the fixture until A4 installs the real handlers.
JNIEXPORT jint JNICALL Java_org_example_probe_a3_RustWebChromeClient_onPermissionRequestNative(JNIEnv *e,jobject c,jstring id,jstring resource){return 2;}
JNIEXPORT jboolean JNICALL Java_org_example_probe_a3_RustWebChromeClient_onGeolocationPermissionRequestNative(JNIEnv *e,jobject c,jstring id,jstring origin){return JNI_TRUE;}
