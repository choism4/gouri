//go:build android && cgo

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Android c-shared host for the Baseline sample app (org.example.baseline).
// Adapted from mobile/{jni_android.go,binding_android.go,web_env_android.go,
// web_pipe_android.go,loop_android.go,loop_host.go,web_destroy.go}.
package main

/*
#cgo LDFLAGS: -landroid -llog
#include <android/log.h>
#include <android/looper.h>
#include <jni.h>
#include <stdint.h>
#include <stdlib.h>
#include <unistd.h>

static jint vmOf(JNIEnv *e, JavaVM **vm) { return (*e)->GetJavaVM(e, vm); }
static jint getEnv(JavaVM *v, JNIEnv **e) { return (*v)->GetEnv(v, (void **)e, JNI_VERSION_1_6); }
static jint attach(JavaVM *v, JNIEnv **e) { return (*v)->AttachCurrentThreadAsDaemon(v, e, NULL); }
static jint detach(JavaVM *v) { return (*v)->DetachCurrentThread(v); }
static int push(JNIEnv *e) { return (*e)->PushLocalFrame(e, 32); }
static void pop(JNIEnv *e) { (*e)->PopLocalFrame(e, NULL); }
static int hasException(JNIEnv *e) { return (*e)->ExceptionCheck(e); }
static int clearException(JNIEnv *e) {
    if (!(*e)->ExceptionCheck(e)) return 0;
    (*e)->ExceptionClear(e);
    return 1;
}
static uintptr_t global(JNIEnv *e, uintptr_t o) { return (uintptr_t)(*e)->NewGlobalRef(e, (jobject)o); }
static uintptr_t local(JNIEnv *e, uintptr_t o) { return (uintptr_t)(*e)->NewLocalRef(e, (jobject)o); }
static void release(JNIEnv *e, uintptr_t o) { (*e)->DeleteGlobalRef(e, (jobject)o); }
static int same(JNIEnv *e, uintptr_t a, uintptr_t b) { return (*e)->IsSameObject(e, (jobject)a, (jobject)b); }
static jmethodID method(JNIEnv *e, uintptr_t o, char *n, char *s) {
    jclass c = (*e)->GetObjectClass(e, (jobject)o);
    if (!c) return NULL;
    jmethodID m = (*e)->GetMethodID(e, c, n, s);
    (*e)->DeleteLocalRef(e, c);
    return m;
}
static uintptr_t objectCall(JNIEnv *e, uintptr_t o, jmethodID m, uintptr_t a) {
    jvalue arg = {.l = (jobject)a};
    return (uintptr_t)(*e)->CallObjectMethodA(e, (jobject)o, m, &arg);
}
static int intCall(JNIEnv *e, uintptr_t o, jmethodID m, uintptr_t a) {
    jvalue arg = {.l = (jobject)a};
    return (*e)->CallIntMethodA(e, (jobject)o, m, &arg);
}
static int boolCall(JNIEnv *e, uintptr_t o, jmethodID m) { return (*e)->CallBooleanMethodA(e, (jobject)o, m, NULL); }
static uintptr_t stringOf(JNIEnv *e, char *s) { return (uintptr_t)(*e)->NewStringUTF(e, s); }
static const char *chars(JNIEnv *e, uintptr_t s) { return (*e)->GetStringUTFChars(e, (jstring)s, NULL); }
static void done(JNIEnv *e, uintptr_t s, const char *p) { (*e)->ReleaseStringUTFChars(e, (jstring)s, p); }
static int length(JNIEnv *e, uintptr_t str) { return (*e)->GetStringLength(e, (jstring)str); }
static void copyString(JNIEnv *e, uintptr_t str, int n, jchar *buf) { (*e)->GetStringRegion(e, (jstring)str, 0, n, buf); }
static void logProbe(char *tag, char *s) { __android_log_write(4, tag, s); }
static uintptr_t exceptionText(JNIEnv *e) {
    jthrowable t = (*e)->ExceptionOccurred(e);
    if (!t) return 0;
    (*e)->ExceptionClear(e);
    jmethodID m = method(e, (uintptr_t)t, "toString", "()Ljava/lang/String;");
    return m ? (uintptr_t)(*e)->CallObjectMethodA(e, t, m, NULL) : 0;
}
static int sdk(JNIEnv *e) {
    jclass c = (*e)->FindClass(e, "android/os/Build$VERSION");
    if (!c) return 0;
    jfieldID f = (*e)->GetStaticFieldID(e, c, "SDK_INT", "I");
    return f ? (*e)->GetStaticIntField(e, c, f) : 0;
}
static uintptr_t newMetrics(JNIEnv *e) {
    jclass c = (*e)->FindClass(e, "android/util/DisplayMetrics");
    if (!c) return 0;
    jmethodID m = (*e)->GetMethodID(e, c, "<init>", "()V");
    return m ? (uintptr_t)(*e)->NewObjectA(e, c, m, NULL) : 0;
}
static void realMetrics(JNIEnv *e, uintptr_t d, jmethodID m, uintptr_t metrics) {
    jvalue arg = {.l = (jobject)metrics};
    (*e)->CallVoidMethodA(e, (jobject)d, m, &arg);
}
static int field(JNIEnv *e, uintptr_t o, char *name) {
    jclass c = (*e)->GetObjectClass(e, (jobject)o);
    if (!c) return 0;
    jfieldID f = (*e)->GetFieldID(e, c, name, "I");
    return f ? (*e)->GetIntField(e, (jobject)o, f) : 0;
}
static uintptr_t item(JNIEnv *e, uintptr_t o, jmethodID m, int index) {
    jvalue arg = {.i = index};
    return (uintptr_t)(*e)->CallObjectMethodA(e, (jobject)o, m, &arg);
}
static uintptr_t makeObject(JNIEnv *e, uintptr_t cls, const char *sig, uintptr_t x, uintptr_t y, uintptr_t z) {
    jmethodID m = (*e)->GetMethodID(e, (jclass)cls, "<init>", sig);
    if (!m) return 0;
    jvalue args[] = {{.l = (jobject)x}, {.l = (jobject)y}, {.l = (jobject)z}};
    return (uintptr_t)(*e)->NewObjectA(e, (jclass)cls, m, args);
}
static uintptr_t invokeWeb(JNIEnv *e, uintptr_t r, jmethodID m, char kind, char arg, jint i, uintptr_t x, uintptr_t y, uintptr_t z, uintptr_t w) {
    jvalue args[] = {{.l = (jobject)x}, {.l = (jobject)y}, {.l = (jobject)z}, {.l = (jobject)w}};
    if (arg == 'Z') args[0].z = (jboolean)i;
    if (arg == 'I') args[0].i = i;
    switch (kind) {
    case 'V': (*e)->CallVoidMethodA(e, (jobject)r, m, args); return 0;
    case 'Z': return (*e)->CallBooleanMethodA(e, (jobject)r, m, args);
    case 'I': return (*e)->CallIntMethodA(e, (jobject)r, m, args);
    default: return (uintptr_t)(*e)->CallObjectMethodA(e, (jobject)r, m, args);
    }
}
static uintptr_t text16(JNIEnv *e, jchar *s, int n) { return (uintptr_t)(*e)->NewString(e, s, n); }
static uintptr_t stringsArray(JNIEnv *e, int n) {
    jclass c = (*e)->FindClass(e, "java/lang/String");
    return c ? (uintptr_t)(*e)->NewObjectArray(e, n, c, NULL) : 0;
}
static void putString(JNIEnv *e, uintptr_t arr, int i, uintptr_t str) {
    (*e)->SetObjectArrayElement(e, (jobjectArray)arr, i, (jstring)str);
    (*e)->DeleteLocalRef(e, (jstring)str);
}
static uintptr_t hashClass(JNIEnv *e) { return (uintptr_t)(*e)->FindClass(e, "java/util/HashMap"); }
static void debugging(JNIEnv *e, uintptr_t c, int b) {
    jmethodID m = (*e)->GetStaticMethodID(e, (jclass)c, "setWebContentsDebuggingEnabled", "(Z)V");
    if (m) (*e)->CallStaticVoidMethod(e, (jclass)c, m, b);
}
static uintptr_t bodyArray(JNIEnv *e, jbyte *bytes, jsize count) {
    jbyteArray a = (*e)->NewByteArray(e, count);
    if (a && count) (*e)->SetByteArrayRegion(e, a, 0, count, bytes);
    return (uintptr_t)a;
}
static uintptr_t streamClass(JNIEnv *e) { return (uintptr_t)(*e)->FindClass(e, "java/io/ByteArrayInputStream"); }
static uintptr_t resource(JNIEnv *e, uintptr_t mime, uintptr_t encoding, jint code, uintptr_t reason, uintptr_t headers, uintptr_t stream) {
    jclass cls = (*e)->FindClass(e, "android/webkit/WebResourceResponse");
    if (!cls) return 0;
    jmethodID m = (*e)->GetMethodID(e, cls, "<init>", "(Ljava/lang/String;Ljava/lang/String;ILjava/lang/String;Ljava/util/Map;Ljava/io/InputStream;)V");
    if (!m) return 0;
    jvalue args[] = {{.l = (jobject)mime}, {.l = (jobject)encoding}, {.i = code}, {.l = (jobject)reason}, {.l = (jobject)headers}, {.l = (jobject)stream}};
    return (uintptr_t)(*e)->NewObjectA(e, cls, m, args);
}
static int addPipe(ALooper *loop, int fd, int ident) {
    return ALooper_addFd(loop, fd, ident, ALOOPER_EVENT_INPUT, NULL, NULL);
}
static int pollOnce(int timeout) { return ALooper_pollOnce(timeout, NULL, NULL, NULL); }
int registerSampleWebPipe(int fd);
*/
import "C"

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	runtimewry "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/wry"
	w "github.com/choism4/gouri/internal/port/wry/android"
)

func main() {}

type env struct{ raw *C.JNIEnv }
type webEnv struct{ env }

func (e webEnv) TaoEnv() a.Env { return e.env }

var (
	javaVM        atomic.Pointer[C.JavaVM]
	globals       atomic.Int32
	webRegistered = make(chan struct{})
	webRegOnce    sync.Once
	events        a.Events
	glue          = a.New(sampleIdentifier, hooks{})
	ui            uiHost
	views         = w.NewMainPipe(&ui, sampleIdentifier, false)
	host          = newAndroidHost()
)

func cstr(s string) (*C.char, func()) {
	p := C.CString(s)
	return p, func() { C.free(unsafe.Pointer(p)) }
}

func logLine(tag, line string) {
	t, free := cstr(tag)
	defer free()
	s, free := cstr(line)
	defer free()
	C.logProbe(t, s)
}

func record(line string) { logLine("Probe", line) }

func protectFor(name string, run func() error) (status C.int) {
	defer func() {
		if recover() != nil {
			slog.Error(name + ": panic in native callback")
			logLine(name, "panic in native callback")
			status = -2
		}
	}()
	if err := run(); err != nil {
		slog.Warn(name+": native callback failed", "error", err)
		logLine(name, err.Error())
		return -1
	}
	return 0
}

func (e env) check(op string) error {
	if C.hasException(e.raw) != 0 {
		msg := C.exceptionText(e.raw)
		text := "failed to read Java exception"
		if C.clearException(e.raw) == 0 && msg != 0 {
			text = e.stringValue(a.Ref(msg))
		}
		err := a.NewJniCallError(fmt.Errorf("Java exception in %s", op), &text)
		logLine("tao", err.Error())
		return err
	}
	return nil
}

func (e env) ref(op string, r C.uintptr_t) (a.Ref, error) {
	if err := e.check(op); err != nil {
		return 0, err
	}
	if r == 0 {
		return 0, fmt.Errorf("%s returned null", op)
	}
	return a.Ref(r), nil
}

func (e env) Global(r a.Ref) (a.Ref, error) {
	out, err := e.ref("NewGlobalRef", C.global(e.raw, C.uintptr_t(r)))
	if err == nil {
		globals.Add(1)
	}
	return out, err
}

func (e env) Local(r a.Ref) (a.Ref, error) {
	out := C.local(e.raw, C.uintptr_t(r))
	if C.clearException(e.raw) != 0 || out == 0 {
		return 0, errors.New("NewLocalRef failed")
	}
	return a.Ref(out), nil
}

func (e env) DeleteGlobal(r a.Ref) {
	C.release(e.raw, C.uintptr_t(r))
	globals.Add(-1)
}

func (e env) method(r a.Ref, name, sig string) (C.jmethodID, error) {
	n, free := cstr(name)
	defer free()
	s, free := cstr(sig)
	defer free()
	m := C.method(e.raw, C.uintptr_t(r), n, s)
	if err := e.check(name); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("method %s missing", name)
	}
	return m, nil
}

func (e env) object(r a.Ref, name, sig string, arg a.Ref) (a.Ref, error) {
	m, err := e.method(r, name, sig)
	if err != nil {
		return 0, err
	}
	return e.ref(name, C.objectCall(e.raw, C.uintptr_t(r), m, C.uintptr_t(arg)))
}

func (e env) integer(r a.Ref, name, sig string, arg a.Ref) (a.ActivityID, error) {
	m, err := e.method(r, name, sig)
	if err != nil {
		return 0, err
	}
	id := C.intCall(e.raw, C.uintptr_t(r), m, C.uintptr_t(arg))
	return a.ActivityID(id), e.check(name)
}

func (e env) AppClass(r a.Ref, name string) (a.Ref, error) {
	s, free := cstr(name)
	defer free()
	str, err := e.ref("NewStringUTF", C.stringOf(e.raw, s))
	if err != nil {
		return 0, err
	}
	return e.object(r, "getAppClass", "(Ljava/lang/String;)Ljava/lang/Class;", str)
}

func (e env) StartActivity(r, cls a.Ref) (a.ActivityID, error) {
	return e.integer(r, "startActivity", "(Ljava/lang/Class;)I", cls)
}

func (e env) frame(run func() error) error {
	if C.push(e.raw) < 0 {
		C.clearException(e.raw)
		return errors.New("PushLocalFrame failed")
	}
	defer C.pop(e.raw)
	return run()
}

func (e env) stringValue(s a.Ref) string {
	text, _ := e.readString(s)
	return text
}

func (e env) headerBytes(s a.Ref) (string, error) {
	if s == 0 {
		return "", errors.New("null Java header")
	}
	ptr := C.chars(e.raw, C.uintptr_t(s))
	if ptr != nil {
		defer C.done(e.raw, C.uintptr_t(s), ptr)
	}
	if err := e.check("GetStringUTFChars"); err != nil {
		return "", err
	}
	if ptr == nil {
		return "", errors.New("missing header bytes")
	}
	return C.GoString(ptr), nil
}

func (e env) readString(s a.Ref) (string, error) {
	if s == 0 {
		return "", errors.New("null Java string")
	}
	n := C.length(e.raw, C.uintptr_t(s))
	if C.clearException(e.raw) != 0 {
		return "", errors.New("GetStringLength failed")
	}
	if n == 0 {
		return "", nil
	}
	buf := make([]uint16, int(n))
	C.copyString(e.raw, C.uintptr_t(s), n, (*C.jchar)(unsafe.Pointer(&buf[0])))
	if C.clearException(e.raw) != 0 {
		return "", errors.New("GetStringRegion failed")
	}
	return string(utf16.Decode(buf)), nil
}

func (e env) SDK() int {
	n := C.sdk(e.raw)
	if e.check("SDK_INT") != nil {
		return 0
	}
	return int(n)
}
func (e env) CurrentWindowMetrics(m a.Ref) (a.Ref, error) {
	return e.object(m, "getCurrentWindowMetrics", "()Landroid/view/WindowMetrics;", 0)
}
func (e env) Bounds(m a.Ref) (a.Ref, error) {
	return e.object(m, "getBounds", "()Landroid/graphics/Rect;", 0)
}
func (e env) Width(r a.Ref) (int32, error) {
	n, err := e.integer(r, "width", "()I", 0)
	return int32(n), err
}
func (e env) Height(r a.Ref) (int32, error) {
	n, err := e.integer(r, "height", "()I", 0)
	return int32(n), err
}
func (e env) DefaultDisplay(m a.Ref) (a.Ref, error) {
	return e.object(m, "getDefaultDisplay", "()Landroid/view/Display;", 0)
}
func (e env) NewDisplayMetrics() (a.Ref, error) { return e.ref("DisplayMetrics", C.newMetrics(e.raw)) }
func (e env) RealMetrics(d, m a.Ref) error {
	mID, err := e.method(d, "getRealMetrics", "(Landroid/util/DisplayMetrics;)V")
	if err != nil {
		return err
	}
	C.realMetrics(e.raw, C.uintptr_t(d), mID, C.uintptr_t(m))
	return e.check("getRealMetrics")
}
func (e env) field(m a.Ref, name string) (int32, error) {
	key, free := cstr(name)
	defer free()
	return int32(C.field(e.raw, C.uintptr_t(m), key)), e.check(name)
}
func (e env) WidthPixels(m a.Ref) (int32, error)  { return e.field(m, "widthPixels") }
func (e env) HeightPixels(m a.Ref) (int32, error) { return e.field(m, "heightPixels") }

func webRef(r a.Ref, err error) (w.Ref, error)       { return w.Ref(r), err }
func (e webEnv) Global(r w.Ref) (w.Ref, error)       { return webRef(e.env.Global(a.Ref(r))) }
func (e webEnv) Local(r w.Ref) (w.Ref, error)        { return webRef(e.env.Local(a.Ref(r))) }
func (e webEnv) DeleteGlobal(r w.Ref)                { e.env.DeleteGlobal(a.Ref(r)) }
func (e webEnv) Frame(f func() error) error          { return e.frame(f) }
func (e webEnv) HeaderBytes(r w.Ref) (string, error) { return e.headerBytes(a.Ref(r)) }
func (e webEnv) Text(r w.Ref) (string, error)        { return e.readString(a.Ref(r)) }
func (e webEnv) AppClass(r w.Ref, name string) (w.Ref, error) {
	return webRef(e.env.AppClass(a.Ref(r), name))
}
func (e webEnv) optional(s *string) (w.Ref, error) {
	if s == nil {
		return 0, nil
	}
	return e.String(*s)
}
func (e webEnv) String(s string) (w.Ref, error) {
	data := append(utf16.Encode([]rune(s)), 0)
	return webRef(e.ref("NewString", C.text16(e.raw, (*C.jchar)(unsafe.Pointer(&data[0])), C.int(len(data)-1))))
}
func (e webEnv) Strings(ss []string) (w.Ref, error) {
	r, err := e.ref("NewObjectArray", C.stringsArray(e.raw, C.int(len(ss))))
	if err != nil {
		return 0, err
	}
	for i, s := range ss {
		v, err := e.String(s)
		if err != nil {
			return 0, err
		}
		C.putString(e.raw, C.uintptr_t(r), C.int(i), C.uintptr_t(v))
		if err = e.check("SetObjectArrayElement"); err != nil {
			return 0, err
		}
	}
	return w.Ref(r), nil
}
func (e webEnv) Headers(headers map[string]string) (w.Ref, error) {
	cls, err := e.ref("HashMap", C.hashClass(e.raw))
	if err != nil {
		return 0, err
	}
	r, err := e.New(w.Ref(cls), "()V")
	if err != nil {
		return 0, err
	}
	for k, v := range headers {
		err = e.frame(func() error {
			key, err := e.String(k)
			if err != nil {
				return err
			}
			val, err := e.String(v)
			if err != nil {
				return err
			}
			_, err = e.Call(r, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", w.Arg{Object: key}, w.Arg{Object: val})
			return err
		})
		if err != nil {
			return 0, err
		}
	}
	return r, nil
}
func (e webEnv) New(cls w.Ref, sig string, args ...w.Ref) (w.Ref, error) {
	var x [3]w.Ref
	if len(args) > len(x) {
		return 0, errors.New("too many constructor arguments")
	}
	copy(x[:], args)
	s, free := cstr(sig)
	defer free()
	return webRef(e.ref("NewObject", C.makeObject(e.raw, C.uintptr_t(cls), s, C.uintptr_t(x[0]), C.uintptr_t(x[1]), C.uintptr_t(x[2]))))
}
func (e webEnv) Call(r w.Ref, name, sig string, args ...w.Arg) (w.Value, error) {
	var x [4]w.Arg
	end := strings.IndexByte(sig, ')')
	if r == 0 || len(args) > len(x) || end < 1 || end+1 >= len(sig) {
		return w.Value{}, errors.New("invalid JNI method call")
	}
	copy(x[:], args)
	m, err := e.method(a.Ref(r), name, sig)
	if err != nil {
		return w.Value{}, err
	}
	kind := sig[end+1]
	out := C.invokeWeb(e.raw, C.uintptr_t(r), m, C.char(kind), C.char(sig[1]), C.jint(x[0].Int), C.uintptr_t(x[0].Object), C.uintptr_t(x[1].Object), C.uintptr_t(x[2].Object), C.uintptr_t(x[3].Object))
	if err = e.check(name); err != nil {
		return w.Value{}, err
	}
	if kind == 'L' {
		if sig[end+1:] == "Ljava/lang/String;" {
			if out == 0 {
				return w.Value{}, nil
			}
			text, err := e.readString(a.Ref(out))
			return w.Value{Text: text}, err
		}
		return w.Value{Object: w.Ref(out)}, nil
	}
	return w.Value{Int: int32(out)}, nil
}
func (e webEnv) Debugging(cls w.Ref, enabled bool) error {
	var b C.int
	if enabled {
		b = 1
	}
	C.debugging(e.raw, C.uintptr_t(cls), b)
	return e.check("setWebContentsDebuggingEnabled")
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

func withEnv(vm *C.JavaVM, run func(env, bool) error) (err error) {
	if vm == nil {
		return errors.New("no JavaVM")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var raw *C.JNIEnv
	status := C.getEnv(vm, &raw)
	attached := status == C.JNI_EDETACHED
	if attached {
		if C.attach(vm, &raw) != C.JNI_OK {
			return errors.New("daemon attach failed")
		}
		defer func() {
			if C.detach(vm) != C.JNI_OK || C.getEnv(vm, &raw) != C.JNI_EDETACHED {
				err = errors.Join(err, errors.New("detach failed"))
			}
		}()
	} else if status != C.JNI_OK {
		return errors.New("GetEnv failed")
	}
	return (env{raw}).frame(func() error { return run(env{raw}, attached) })
}

type uiHost struct {
	mu             sync.Mutex
	reader, writer *os.File
}

func (*uiHost) OnUI() bool { return C.gettid() == C.getpid() }
func (*uiHost) WithEnv(fn func(w.Env) error) error {
	return withEnv(javaVM.Load(), func(e env, _ bool) error { return fn(webEnv{e}) })
}
func (h *uiHost) start() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.OnUI() || h.reader != nil {
		return errors.New("unexpected web pipe registration")
	}
	r, wPipe, err := os.Pipe()
	if err != nil {
		return err
	}
	if C.registerSampleWebPipe(C.int(r.Fd())) != 1 {
		return errors.Join(errors.New("register web pipe failed"), r.Close(), wPipe.Close())
	}
	h.reader, h.writer = r, wPipe
	return nil
}
func (h *uiHost) Wake() error {
	h.mu.Lock()
	writer := h.writer
	h.mu.Unlock()
	if writer == nil {
		return w.ErrGone
	}
	_, err := writer.Write([]byte{1})
	return err
}

type androidHost struct {
	driver   *ndkDriver
	pipe     func() ([2]*os.File, error)
	attached atomic.Bool
	closed   atomic.Bool
}
type ndkDriver struct{ looper *C.ALooper }

func newAndroidHost() *androidHost {
	return &androidHost{driver: &ndkDriver{}, pipe: a.NewEventPipe()}
}
func (h *androidHost) Attach() error {
	if !h.attached.CompareAndSwap(false, true) {
		return errors.New("Android host already attached")
	}
	pair, err := h.pipe()
	if err != nil {
		h.closed.Store(true)
		return err
	}
	loop := C.ALooper_prepare(C.ALOOPER_PREPARE_ALLOW_NON_CALLBACKS)
	if loop == nil {
		h.closed.Store(true)
		return errors.Join(errors.New("ALooper_prepare failed"), pair[0].Close(), pair[1].Close())
	}
	if C.addPipe(loop, C.int(pair[0].Fd()), a.PipeIdent) != 1 {
		h.closed.Store(true)
		return errors.Join(errors.New("ALooper_addFd failed"), pair[0].Close(), pair[1].Close())
	}
	C.ALooper_acquire(loop)
	h.driver.looper = loop
	return nil
}
func (h *androidHost) Owner() bool {
	return !h.closed.Load() && h.driver.looper != nil && C.ALooper_forThread() == h.driver.looper
}
func (h *androidHost) Poll(timeout time.Duration) (int, error) {
	if !h.Owner() {
		return 0, a.ErrWrongThread
	}
	ms := int64(-1)
	if timeout >= 0 {
		ms = min(timeout.Milliseconds(), math.MaxInt32)
	}
	id := int(C.pollOnce(C.int(ms)))
	if id == C.ALOOPER_POLL_ERROR {
		return 0, errors.New("ALooper_pollOnce failed")
	}
	return id, nil
}
func (h *androidHost) Read() (a.Record, error) {
	if !h.Owner() {
		return a.Record{}, a.ErrWrongThread
	}
	pair, err := h.pipe()
	if err != nil {
		return a.Record{}, err
	}
	return a.PollEvents(pair[0])
}
func (h *androidHost) Write(r a.Record) error {
	if h.closed.Load() {
		return nil
	}
	pair, err := h.pipe()
	if err != nil {
		return err
	}
	err = a.Wake(pair[1], r)
	if h.closed.Load() {
		return nil
	}
	return err
}
func (h *androidHost) Wake() {
	if h.driver.looper != nil {
		C.ALooper_wake(h.driver.looper)
	}
}
func (h *androidHost) Close() error {
	if h.closed.Load() || !h.Owner() {
		if h.closed.Load() {
			return nil
		}
		return a.ErrWrongThread
	}
	h.closed.Store(true)
	pair, _ := h.pipe()
	status := C.ALooper_removeFd(h.driver.looper, C.int(pair[0].Fd()))
	C.ALooper_release(h.driver.looper)
	h.driver.looper = nil
	var rmErr error
	if status != 1 {
		rmErr = fmt.Errorf("ALooper_removeFd returned %d", status)
	}
	return errors.Join(rmErr, pair[0].Close(), pair[1].Close())
}
func (*androidHost) WithEnv(run func(a.WindowEnv) error) error {
	return withEnv(javaVM.Load(), func(e env, _ bool) error { return run(e) })
}

func redirectLogs() (io.ReadCloser, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer writer.Close()
	if C.dup2(C.int(writer.Fd()), 1) < 0 || C.dup2(C.int(writer.Fd()), 2) < 0 {
		reader.Close()
		return nil, errors.New("redirecting stdout or stderr failed")
	}
	return reader, nil
}

type hooks struct{}

func (hooks) Setup(_ a.ActivityID, activity a.Ref) {
	if err := withEnv(javaVM.Load(), func(e env, _ bool) error {
		return views.AndroidSetup(webEnv{e}, w.Ref(activity))
	}); err != nil {
		panic(err)
	}
}

func (hooks) First() {
	b := &a.Backend{
		Native: host,
		Glue:   glue,
		Events: &events,
		Exit: func(code int32, err error) {
			if err != nil {
				logLine("Probe", err.Error())
				os.Exit(1)
			}
			os.Exit(int(code))
		},
	}
	if err := b.StartMain(redirectLogs, func(_ int32, tag, line string) { logLine(tag, line) }, func(l *a.EventLoop) {
		protectFor("tauri", func() error {
			<-webRegistered
			factory := runtimewry.Type{System: runtimewry.NativeSystem(b, l, views)}
			_, err := runSampleApp(factory, sampleHooks{
				target:         acl.TargetAndroid,
				record:         record,
				androidCreated: func(rt.CreationContext) error { return nil },
				evalOnEcho:     true,
				handleExit:     true,
				finishActivity: func(handle *tauri.AppHandle) error {
					if handle == nil {
						return errors.New("missing app handle")
					}
					handle.RuntimeHandle().RunOnAndroidContext(func(e, activity, view any) {
						if view == nil {
							record("FAIL")
							return
						}
						if _, err := e.(w.Env).Call(activity.(w.Ref), "finishAffinity", "()V"); err != nil {
							record("FAIL")
						}
					}, func() { record("FAIL") })
					return nil
				},
			})
			return err
		})
	}); err != nil {
		panic(err)
	}
}

func (hooks) Lifecycle(id a.ActivityID, kind string) {
	if err := events.Lifecycle(host, id, kind); err != nil {
		panic(err)
	}
}

type intentReader struct {
	env
	r a.Ref
}

func (i intentReader) text(r a.Ref, name string) (string, error) {
	m, err := i.method(r, name, "()Ljava/lang/String;")
	if err != nil {
		return "", err
	}
	s := C.objectCall(i.raw, C.uintptr_t(r), m, 0)
	if err := i.check(name); err != nil {
		return "", err
	}
	return i.stringValue(a.Ref(s)), nil
}

func (i intentReader) Action() (string, error) { return i.text(i.r, "getAction") }
func (i intentReader) MIME() string            { s, _ := i.text(i.r, "getType"); return s }
func (i intentReader) Data() string            { s, _ := i.text(i.r, "getDataString"); return s }
func (i intentReader) extra(r a.Ref, name, sig, key string) a.Ref {
	k, free := cstr(key)
	defer free()
	s, err := i.ref("NewStringUTF", C.stringOf(i.raw, k))
	if err != nil {
		return 0
	}
	v, _ := i.object(r, name, sig, s)
	return v
}
func (i intentReader) Text() string {
	return i.stringValue(i.extra(i.r, "getStringExtra", "(Ljava/lang/String;)Ljava/lang/String;", "android.intent.extra.TEXT"))
}
func (i intentReader) ClipURIs() ([]string, error) {
	data, err := i.object(i.r, "getClipData", "()Landroid/content/ClipData;", 0)
	if err != nil {
		return nil, nil
	}
	count, err := i.integer(data, "getItemCount", "()I", 0)
	if err != nil || count <= 0 {
		return nil, nil
	}
	get, err := i.method(data, "getItemAt", "(I)Landroid/content/ClipData$Item;")
	if err != nil {
		return nil, err
	}
	var uris []string
	for index := 0; index < int(count); index++ {
		err = i.frame(func() error {
			clip, err := i.ref("getItemAt", C.item(i.raw, C.uintptr_t(data), get, C.int(index)))
			if err != nil {
				return err
			}
			uri, err := i.object(clip, "getUri", "()Landroid/net/Uri;", 0)
			if err != nil {
				return nil
			}
			s, err := i.text(uri, "toString")
			if err == nil {
				uris = append(uris, s)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return uris, nil
}
func (i intentReader) Stream() (string, error) {
	extras, err := i.object(i.r, "getExtras", "()Landroid/os/Bundle;", 0)
	if err != nil {
		return "", nil
	}
	uri := i.extra(extras, "get", "(Ljava/lang/String;)Ljava/lang/Object;", "android.intent.extra.STREAM")
	if uri == 0 {
		return "", nil
	}
	return i.text(uri, "toString")
}

func (hooks) Intent(r a.Ref) {
	if events.Closed() {
		return
	}
	err := host.WithEnv(func(e a.WindowEnv) error { return events.HandleIntent(host, intentReader{e.(env), r}) })
	if err != nil {
		panic(err)
	}
}

func (e env) create(id a.ActivityID, r a.Ref) error {
	var vm *C.JavaVM
	if C.vmOf(e.raw, &vm) != C.JNI_OK {
		return errors.New("GetJavaVM failed")
	}
	javaVM.CompareAndSwap(nil, vm)
	if javaVM.Load() != vm {
		return errors.New("unexpected second VM")
	}
	name, err := e.object(r, "getLocalClassName", "()Ljava/lang/String;", 0)
	if err != nil {
		return err
	}
	chars := C.chars(e.raw, C.uintptr_t(name))
	if chars == nil {
		return e.check("getLocalClassName")
	}
	defer C.done(e.raw, C.uintptr_t(name), chars)
	app, err := e.object(r, "getApplicationContext", "()Landroid/content/Context;", 0)
	if err != nil {
		return err
	}
	manager, err := e.object(r, "getWindowManager", "()Landroid/view/WindowManager;", 0)
	if err != nil {
		return err
	}
	intent, err := e.object(r, "getIntent", "()Landroid/content/Intent;", 0)
	if err != nil {
		return err
	}
	return glue.OnCreate(e, id, C.GoString(chars), app, r, manager, intent)
}

func (e env) dispatch(op string, r a.Ref, focus bool) error {
	switch op {
	case "onFirstActivityCreateWry":
		if err := ui.start(); err != nil {
			return err
		}
		webRegOnce.Do(func() { close(webRegistered) })
		return nil
	case "onFirstActivityCreate":
		glue.OnFirstActivityCreate()
		return nil
	case "onLowMemory":
		glue.OnLowMemory()
		return nil
	case "onNewIntent":
		glue.OnNewIntent(r)
		return nil
	}
	id, err := e.integer(r, "getId", "()I", 0)
	sameObject := func(current a.Ref) bool { return C.same(e.raw, C.uintptr_t(current), C.uintptr_t(r)) != 0 }
	if op == "onDestroy" {
		matched, err := glue.DestroyCallback(e, id, err, sameObject, func() (bool, error) {
			m, err := e.method(r, "isChangingConfigurations", "()Z")
			if err != nil {
				return false, err
			}
			changing := C.boolCall(e.raw, C.uintptr_t(r), m)
			return changing != 0, e.check(op)
		})
		if !matched && err == nil {
			logLine("tao", "stale-ignored")
		}
		return err
	}
	if err != nil {
		return err
	}
	if op != "onCreate" {
		same, err := glue.MatchActivity(e, id, sameObject)
		if err != nil {
			return err
		}
		if !same {
			logLine("tao", "stale-ignored")
			return nil
		}
	}
	switch op {
	case "onCreate":
		return e.create(id, r)
	case "onStart":
		glue.OnStart(id)
	case "onResume":
		glue.OnResume(id)
	case "onPause":
		glue.OnPause(id)
	case "onStop":
		glue.OnStop(id)
	case "onWindowFocusChanged":
		glue.OnWindowFocusChanged(id, focus)
	default:
		return fmt.Errorf("unknown JNI entry %s", op)
	}
	return nil
}

//export SampleDispatch
func SampleDispatch(raw *C.JNIEnv, op *C.char, ref C.uintptr_t, focus C.int) C.int {
	return protectFor("tao", func() error {
		e := env{raw}
		return e.frame(func() error { return e.dispatch(C.GoString(op), a.Ref(ref), focus != 0) })
	})
}

//export SampleWebBinding
func SampleWebBinding(raw *C.JNIEnv, method *C.char, keyRef, x, y, z C.uintptr_t, number C.jint) (out C.uintptr_t) {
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

//export SampleWebReady
func SampleWebReady() C.int {
	status := protectFor("wry", func() error {
		var buf [1]byte
		if _, err := ui.reader.Read(buf[:]); err != nil {
			return err
		}
		return views.Recv()
	})
	if status != 0 {
		protectFor("wry", func() error {
			cleanup := ui.WithEnv(func(e w.Env) error { views.Shutdown(e); return nil })
			ui.mu.Lock()
			defer ui.mu.Unlock()
			return errors.Join(cleanup, ui.reader.Close(), ui.writer.Close())
		})
	}
	return status
}

//export SampleWebDestroy
func SampleWebDestroy(raw *C.JNIEnv, activity, id C.uintptr_t) C.int {
	return protectFor("wry", func() error {
		e := webEnv{env{raw}}
		return e.frame(func() error {
			key, err := e.Call(w.Ref(activity), "getId", "()I")
			if err != nil {
				return err
			}
			changing, err := e.Call(w.Ref(activity), "isChangingConfigurations", "()Z")
			if err != nil {
				return err
			}
			err = views.DestroyObserved(w.ActivityID(key.Int), e.stringValue(a.Ref(id)), changing.Int != 0, func(global w.Ref) bool {
				return C.same(raw, C.uintptr_t(global), activity) != 0
			}, func() {
				logLine("wry", fmt.Sprintf("globals-%d", globals.Load()))
			})
			if errors.Is(err, w.ErrGone) {
				return nil
			}
			return err
		})
	})
}

//export Java_app_tauri_plugin_PluginManager_handlePluginResponse
func Java_app_tauri_plugin_PluginManager_handlePluginResponse(raw *C.JNIEnv, _ C.jobject, id C.jint, success, failure C.jstring) {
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
func Java_app_tauri_plugin_PluginManager_sendChannelData(raw *C.JNIEnv, _ C.jobject, id C.jlong, data C.jstring) {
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
