// Android ABI for the rendered K1 package. All references are JNI locals.
#include <jni.h>
#include "_cgo_export.h"
#define RUST(fn) Java_org_example_probe_a3_Rust_##fn
#define ARG(x) ((uintptr_t)(x))
#define CALL(op,a,b,d,n) WebBinding(e,#op,ARG(key),ARG(a),ARG(b),ARG(d),n)
#define NOTICE(fn) JNIEXPORT void JNICALL RUST(fn)(JNIEnv *e,jclass c,jstring key,jstring text){CALL(fn,text,0,0,0);}
NOTICE(onPageLoading)
NOTICE(onPageLoaded)
NOTICE(handleReceivedTitle)
JNIEXPORT jobject JNICALL RUST(handleRequest)(JNIEnv *e,jclass c,jstring key,jobject req,jboolean start){
    return (jobject)CALL(handleRequest,req,0,0,start);
}
JNIEXPORT jboolean JNICALL RUST(shouldOverride)(JNIEnv *e,jclass c,jstring key,jstring url){
    return CALL(shouldOverride,url,0,0,0);
}
JNIEXPORT void JNICALL RUST(onEval)(JNIEnv *e,jclass c,jstring key,jint id,jstring result){
    CALL(onEval,result,0,0,id);
}
JNIEXPORT void JNICALL RUST(ipc)(JNIEnv *e,jclass c,jstring key,jstring url,jstring message,jstring origin,jboolean main){
    CALL(ipc,url,message,origin,main);
}
JNIEXPORT jstring JNICALL RUST(assetLoaderDomain)(JNIEnv *e,jclass c,jstring key){
    return (jstring)CALL(assetLoaderDomain,0,0,0,0);
}
JNIEXPORT jstring JNICALL Java_org_example_probe_a3_Ipc_ipcOrigin(JNIEnv *e,jclass c,jstring key){
    return (jstring)CALL(ipcOrigin,0,0,0,0);
}
JNIEXPORT jint JNICALL Java_org_example_probe_a3_RustWebChromeClient_onPermissionRequestNative(JNIEnv *e,jobject self,jstring key,jstring resource){
    return CALL(permission,resource,0,0,0);
}
JNIEXPORT jboolean JNICALL Java_org_example_probe_a3_RustWebChromeClient_onGeolocationPermissionRequestNative(JNIEnv *e,jobject self,jstring key,jstring origin){
    return CALL(geolocation,origin,0,0,0);
}
JNIEXPORT void JNICALL Java_org_example_probe_MainActivity_buildPage(JNIEnv *e,jobject activity){
    if(Dispatch(e,"buildPage",(uintptr_t)activity,0) && !(*e)->ExceptionCheck(e)){
        jclass error=(*e)->FindClass(e,"java/lang/IllegalStateException");
        if(error)(*e)->ThrowNew(e,error,"page creation failed");
    }
}
