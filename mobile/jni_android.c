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
