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
