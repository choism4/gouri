// The JVM supplies the outer local frame for each native method. Return
// objects from that frame, never a nested frame already popped by Go.
package main

/*
#include <jni.h>
#include <stdint.h>
static uintptr_t bodyArray(JNIEnv *e, jbyte *bytes, jsize count) {
 jbyteArray a=(*e)->NewByteArray(e,count);
 if (a && count) (*e)->SetByteArrayRegion(e,a,0,count,bytes);
 return (uintptr_t)a;
}
static uintptr_t streamClass(JNIEnv *e){return (uintptr_t)(*e)->FindClass(e,"java/io/ByteArrayInputStream");}
static uintptr_t resource(JNIEnv *e,uintptr_t mime,uintptr_t encoding,jint code,uintptr_t reason,uintptr_t headers,uintptr_t stream){
 jclass cls=(*e)->FindClass(e,"android/webkit/WebResourceResponse");
 if(!cls)return 0;
 jmethodID m=(*e)->GetMethodID(e,cls,"<init>","(Ljava/lang/String;Ljava/lang/String;ILjava/lang/String;Ljava/util/Map;Ljava/io/InputStream;)V");
 if(!m)return 0;
 jvalue args[]={{.l=(jobject)mime},{.l=(jobject)encoding},{.i=code},{.l=(jobject)reason},{.l=(jobject)headers},{.l=(jobject)stream}};
 return (uintptr_t)(*e)->NewObjectA(e,cls,m,args);
}
*/
import "C"
import (
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/wry"
	w "github.com/choism4/gouri/internal/port/wry/android"
	"runtime"
	"unsafe"
)

func (e webEnv) Frame(f func() error) error          { return e.frame(f) }
func (e webEnv) HeaderBytes(r w.Ref) (string, error) { return e.headerBytes(a.Ref(r)) }
func (e webEnv) Text(r w.Ref) (string, error)        { return e.readString(a.Ref(r)) }
func (e webEnv) optional(s *string) (w.Ref, error) {
	if s == nil {
		return 0, nil
	}
	return e.String(*s)
}
func (e webEnv) Response(r w.ResourceResponse) (w.Ref, error) {
	mime, err := e.optional(r.MIME)
	if err != nil {
		return 0, err
	}
	enc, err := e.optional(r.Encoding)
	if err != nil {
		return 0, err
	}
	headers, err := e.Headers(r.Headers)
	if err != nil {
		return 0, err
	}
	cls, err := e.ref("ByteArrayInputStream", C.streamClass(e.raw))
	if err != nil {
		return 0, err
	}
	body, err := e.ref("bodyArray", C.bodyArray(e.raw, (*C.jbyte)(unsafe.Pointer(unsafe.SliceData(r.Body))), C.jsize(len(r.Body))))
	if err != nil {
		return 0, err
	}
	stream, err := e.New(w.Ref(cls), "([B)V", w.Ref(body))
	if err != nil {
		return 0, err
	}
	reason, err := e.String(r.Reason)
	if err != nil {
		return 0, err
	}
	return webRef(e.ref("WebResourceResponse", C.resource(e.raw, C.uintptr_t(mime), C.uintptr_t(enc), C.jint(r.Status), C.uintptr_t(reason), C.uintptr_t(headers), C.uintptr_t(stream))))
}

//export WebBinding
func WebBinding(raw *C.JNIEnv, method *C.char, keyRef, x, y, z C.uintptr_t, number C.jint) (out C.uintptr_t) {
	status := protectFor("wry", func() error {
		e := webEnv{env{raw}}
		key, err := e.Text(w.Ref(keyRef))
		if err != nil {
			return err
		}
		op := C.GoString(method)
		var ref w.Ref
		switch op {
		case "handleRequest":
			ref, err = views.HandleRequest(e, key, w.Ref(x), number != 0)
		case "assetLoaderDomain":
			ref, err = e.optional(views.AssetLoaderDomain(key))
		case "ipcOrigin":
			if origin := views.IPCOrigin(key); origin != "" {
				ref, err = e.String(origin)
			}
		case "geolocation":
			if views.OnGeolocationPermissionRequestNative(key) {
				ref = 1
			}
		default:
			text, err := e.Text(w.Ref(x))
			if err != nil {
				return err
			}
			switch op {
			case "shouldOverride":
				if views.ShouldOverride(key, text) {
					ref = 1
				}
			case "onEval":
				views.OnEval(key, int32(number), text)
			case "ipc":
				body, err := e.Text(w.Ref(y))
				if err != nil {
					return err
				}
				source, err := e.Text(w.Ref(z))
				if err != nil {
					return err
				}
				views.IPC(key, text, body, source, number != 0)
			case "onPageLoading":
				views.PageLoad(key, text, wry.PageLoadStarted)
			case "onPageLoaded":
				views.PageLoad(key, text, wry.PageLoadFinished)
			case "handleReceivedTitle":
				views.HandleReceivedTitle(key, text)
			case "permission":
				ref = w.Ref(views.OnPermissionRequestNative(key, text))
			}
		}
		out = C.uintptr_t(ref)
		return err
	})
	if status != 0 {
		if C.GoString(method) == "shouldOverride" {
			return 1
		}
		return 0
	}
	return out
}

// PluginManager calls back on a JVM-owned thread. The VM owns its outer
// local frame and attachment. Copy UTF-16 before returning to the VM.
//
//export Java_app_tauri_plugin_PluginManager_handlePluginResponse
func Java_app_tauri_plugin_PluginManager_handlePluginResponse(raw *C.JNIEnv, receiver C.jobject, id C.jint, success, failure C.jstring) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	protectFor("tauri", func() error {
		e := env{raw}
		var pair [2]*string
		for i, r := range []C.jstring{success, failure} {
			if r == 0 {
				continue
			}
			text, err := e.readString(a.Ref(r))
			if err != nil {
				tauri.AndroidPluginFailure(int32(id), err)
				return err
			}
			pair[i] = &text
		}
		tauri.HandleAndroidPluginResponse(int32(id), pair[0], pair[1])
		return nil
	})
}

//export Java_app_tauri_plugin_PluginManager_sendChannelData
func Java_app_tauri_plugin_PluginManager_sendChannelData(raw *C.JNIEnv, receiver C.jobject, id C.jlong, data C.jstring) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	protectFor("tauri", func() error {
		text, err := (env{raw}).readString(a.Ref(data))
		if err != nil {
			return err
		}
		return tauri.SendChannelData(uint64(id), text)
	})
}
