// Original Android ABI adapter for tao's ndk_glue callbacks.
// JNI references are opaque handles. No JNIEnv escapes its local frame.
package main

/*
#cgo LDFLAGS: -llog
#include <jni.h>
#include <stdint.h>
#include <stdlib.h>
#include <android/log.h>

static jint vmOf(JNIEnv *e,JavaVM **vm){return (*e)->GetJavaVM(e,vm);}
static jint getEnv(JavaVM *v,JNIEnv **e){return (*v)->GetEnv(v,(void**)e,JNI_VERSION_1_6);}
static jint attach(JavaVM *v,JNIEnv **e){return (*v)->AttachCurrentThreadAsDaemon(v,e,NULL);}
static jint detach(JavaVM *v){return (*v)->DetachCurrentThread(v);}
static int push(JNIEnv *e){return (*e)->PushLocalFrame(e,32);}
static void pop(JNIEnv *e){(*e)->PopLocalFrame(e,NULL);}
static int hasException(JNIEnv *e){return (*e)->ExceptionCheck(e);}
static int clearException(JNIEnv *e){
 if (!(*e)->ExceptionCheck(e)) return 0;
 (*e)->ExceptionClear(e);
 return 1;
}
static uintptr_t global(JNIEnv *e,uintptr_t o){return (uintptr_t)(*e)->NewGlobalRef(e,(jobject)o);}
static uintptr_t local(JNIEnv *e,uintptr_t o){return (uintptr_t)(*e)->NewLocalRef(e,(jobject)o);}
static void release(JNIEnv *e,uintptr_t o){(*e)->DeleteGlobalRef(e,(jobject)o);}
static jmethodID method(JNIEnv *e,uintptr_t o,char *n,char *s){
 jclass c=(*e)->GetObjectClass(e,(jobject)o);
 if (!c) return NULL;
 jmethodID m=(*e)->GetMethodID(e,c,n,s);
 (*e)->DeleteLocalRef(e,c);
 return m;
}
static uintptr_t objectCall(JNIEnv *e,uintptr_t o,jmethodID m,uintptr_t a){
 jvalue arg={.l=(jobject)a};
 return (uintptr_t)(*e)->CallObjectMethodA(e,(jobject)o,m,&arg);
}
static int intCall(JNIEnv *e,uintptr_t o,jmethodID m,uintptr_t a){
 jvalue arg={.l=(jobject)a};
 return (*e)->CallIntMethodA(e,(jobject)o,m,&arg);
}
static int boolCall(JNIEnv *e,uintptr_t o,jmethodID m){return (*e)->CallBooleanMethodA(e,(jobject)o,m,NULL);}
static uintptr_t stringOf(JNIEnv *e,char *s){return (uintptr_t)(*e)->NewStringUTF(e,s);}
static const char *chars(JNIEnv *e,uintptr_t s){return (*e)->GetStringUTFChars(e,(jstring)s,NULL);}
static void done(JNIEnv *e,uintptr_t s,const char *p){(*e)->ReleaseStringUTFChars(e,(jstring)s,p);}
static void logLine(char *tag,char *s){__android_log_write(ANDROID_LOG_INFO,tag,s);}
static int same(JNIEnv *e,uintptr_t a,uintptr_t b){return (*e)->IsSameObject(e,(jobject)a,(jobject)b);}
static uintptr_t exceptionText(JNIEnv *e){
 jthrowable t=(*e)->ExceptionOccurred(e);
 if(!t) return 0;
 (*e)->ExceptionClear(e);
 jmethodID m=method(e,(uintptr_t)t,"toString","()Ljava/lang/String;");
 return m ? (uintptr_t)(*e)->CallObjectMethodA(e,t,m,NULL) : 0;
}
static int sdk(JNIEnv *e){
 jclass c=(*e)->FindClass(e,"android/os/Build$VERSION");
 if (!c) return 0;
 jfieldID f=(*e)->GetStaticFieldID(e,c,"SDK_INT","I");
 return f ? (*e)->GetStaticIntField(e,c,f) : 0;
}
static uintptr_t newMetrics(JNIEnv *e){
 jclass c=(*e)->FindClass(e,"android/util/DisplayMetrics");
 if (!c) return 0;
 jmethodID m=(*e)->GetMethodID(e,c,"<init>","()V");
 return m ? (uintptr_t)(*e)->NewObjectA(e,c,m,NULL) : 0;
}
static void realMetrics(JNIEnv *e,uintptr_t d,jmethodID m,uintptr_t metrics){
 jvalue arg={.l=(jobject)metrics};
 (*e)->CallVoidMethodA(e,(jobject)d,m,&arg);
}
static int field(JNIEnv *e,uintptr_t o,char *name){
 jclass c=(*e)->GetObjectClass(e,(jobject)o);
 if(!c) return 0;
 jfieldID f=(*e)->GetFieldID(e,c,name,"I");
 return f ? (*e)->GetIntField(e,(jobject)o,f) : 0;
}
static uintptr_t item(JNIEnv *e,uintptr_t o,jmethodID m,int index){
 jvalue arg={.i=index};
 return (uintptr_t)(*e)->CallObjectMethodA(e,(jobject)o,m,&arg);
}
static int length(JNIEnv *e,uintptr_t str){return (*e)->GetStringLength(e,(jstring)str);}
static void copyString(JNIEnv *e,uintptr_t str,int n,jchar *buf){
 (*e)->GetStringRegion(e,(jstring)str,0,n,buf);
}
int exerciseThread(JavaVM *);
*/
import "C"

import (
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"sync/atomic"
	"unicode/utf16"
	"unsafe"

	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
)

type env struct{ raw *C.JNIEnv }

var globals atomic.Int32
var javaVM atomic.Pointer[C.JavaVM]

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
	// The registry lock is held here. Never invoke Throwable.toString
	// or any other Java method under that lock.
	out := C.local(e.raw, C.uintptr_t(r))
	if C.clearException(e.raw) != 0 || out == 0 {
		return 0, errors.New("NewLocalRef failed")
	}
	return a.Ref(out), nil
}
func (e env) DeleteGlobal(r a.Ref) { C.release(e.raw, C.uintptr_t(r)); globals.Add(-1) }

func cstr(s string) (*C.char, func()) {
	p := C.CString(s)
	return p, func() { C.free(unsafe.Pointer(p)) }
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

func logLine(tag, line string) {
	t, free := cstr(tag)
	defer free()
	s, free := cstr(line)
	defer free()
	C.logLine(t, s)
}

// The standalone A1 fixture and the K1 activity share the tao hooks.
type hooks struct{}

func (hooks) Setup(id a.ActivityID, activity a.Ref) {
	err := withEnv(javaVM.Load(), func(e env, attached bool) error {
		name, err := e.object(activity, "getLocalClassName", "()Ljava/lang/String;", 0)
		if err != nil {
			return err
		}
		class := e.stringValue(name)
		fixture := ""
		if class == "MainActivity" {
			fixture = "page"
			intent, err := e.object(activity, "getIntent", "()Landroid/content/Intent;", 0)
			if err != nil {
				return err
			}
			// A start from the launcher has no data: getDataString is null then.
			data, err := intentReader{e, intent}.text(intent, "getDataString")
			if err != nil {
				return err
			}
			if data == "https://example.org/document" {
				fixture = "document"
			}
		}
		firstFixture.Do(func() { runtimeFixture <- fixture })
		if class == "a3.ProbeActivity" || class == "MainActivity" {
			return setupWeb(e, activity)
		}
		got, err := e.integer(activity, "setupForTest", "()I", 0)
		if err != nil {
			return err
		}
		if attached || got != id {
			return errors.New("wrong setup thread or ID")
		}
		return nil
	})
	if err != nil {
		panic(err)
	}
}

var packageName string
var glue = a.New(packageName, hooks{})

func (e env) dispatch(op string, r a.Ref, focus bool) error {
	switch op {
	case "onFirstActivityCreateWry":
		if err := ui.start(); err != nil {
			return err
		}
		close(webRegistered)
		return nil
	case "buildView":
		id, err := e.integer(r, "getId", "()I", 0)
		if err == nil {
			go buildView(id)
		}
		return err
	case "onFirstActivityCreate":
		glue.OnFirstActivityCreate()
		return nil
	case "onLowMemory":
		glue.OnLowMemory()
		return nil
	case "onNewIntent":
		glue.OnNewIntent(r)
		return nil
	case "testPanic":
		panic("callback test")
	case "testThread":
		return e.testThread(r)
	case "testReleased":
		if globals.Load() != 1 {
			return fmt.Errorf("retained globals %d", globals.Load())
		}
		logLine("A1", "released-ok")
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
			logLine("A2", "stale-ignored")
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
			// Android can send trailing focus or stop notifications to the
			// outgoing instance. Never apply them to a replacement.
			logLine("A2", "stale-ignored")
			return nil
		}
	}
	switch op {
	case "testCreate":
		return e.testCreate(id, r)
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

func (e env) frame(run func() error) error {
	if C.push(e.raw) < 0 {
		C.clearException(e.raw)
		return errors.New("PushLocalFrame failed")
	}
	defer C.pop(e.raw)
	return run()
}

func protect(run func() error) C.int { return protectFor("tao", run) }
func protectFor(crate string, run func() error) (status C.int) {
	defer func() {
		if recover() != nil {
			slog.Error(crate + ": panic in native callback")
			logLine(crate, "panic in native callback")
			status = -2
		}
	}()
	if err := run(); err != nil {
		slog.Warn(crate+": native callback failed", "error", err)
		logLine(crate, err.Error())
		return -1
	}
	return 0
}

//export Dispatch
func Dispatch(raw *C.JNIEnv, op *C.char, ref C.uintptr_t, focus C.int) C.int {
	return protect(func() error {
		e := env{raw}
		return e.frame(func() error { return e.dispatch(C.GoString(op), a.Ref(ref), focus != 0) })
	})
}

// withEnv pins the goroutine until every local reference has expired.
func withEnv(vm *C.JavaVM, run func(env, bool) error) (err error) {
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
				err = errors.New("detach failed")
			}
		}()
	} else if status != C.JNI_OK {
		return errors.New("GetEnv failed")
	}
	e := env{raw}
	return e.frame(func() error { return run(e, attached) })
}

//export ExerciseWorker
func ExerciseWorker(vm *C.JavaVM) C.int {
	return protect(func() error {
		return withEnv(vm, func(e env, attached bool) error {
			if !attached {
				return errors.New("expected fresh pthread")
			}
			_, err := glue.MainWindowManager(e)
			return err
		})
	})
}

func (e env) testThread(r a.Ref) error {
	vm := javaVM.Load()
	if vm == nil {
		return errors.New("no JavaVM")
	}
	if globals.Load() != 3 {
		return fmt.Errorf("wrong global count %d", globals.Load())
	}
	if err := withEnv(vm, func(b env, attached bool) error {
		if attached || b.raw != e.raw {
			return errors.New("borrowed thread changed")
		}
		if _, err := b.integer(r, "throwForTest", "()I", 0); err == nil {
			return errors.New("missing Java exception")
		}
		_, err := b.integer(r, "getId", "()I", 0)
		return err
	}); err != nil {
		return err
	}
	if C.exerciseThread(vm) != 0 {
		return errors.New("native thread failed")
	}
	logLine("A1", "thread-ok")
	return nil
}

// Hold a local copy across final destroy on the UI thread. The parent's
// manager must also remain available throughout the child's lifetime.
func (e env) testCreate(parent a.ActivityID, r a.Ref) error {
	child, err := glue.CreateActivity(e, parent, "ChildActivity")
	if err != nil {
		return err
	}
	if _, err := glue.ActivityWindowManager(e, parent); err != nil {
		return err
	}
	manager, err := glue.ActivityWindowManager(e, child)
	if err != nil {
		return err
	}
	before, err := e.integer(manager, "hashCode", "()I", 0)
	if err != nil {
		return err
	}
	got, err := e.integer(r, "finishChildForTest", "()I", 0)
	if err != nil {
		return err
	}
	if got != child || globals.Load() != 3 {
		return errors.New("wrong child ID or global count after destroy")
	}
	if _, err := glue.ActivityWindowManager(e, child); err == nil {
		return errors.New("child still registered")
	}
	after, err := e.integer(manager, "hashCode", "()I", 0)
	if err != nil {
		return err
	}
	if before != after {
		return errors.New("local manager changed during destroy")
	}
	logLine("A1", "concurrent-destroy-ok")
	return nil
}

// WindowManager metrics, mod.rs 969–1067.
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
	method, err := e.method(d, "getRealMetrics", "(Landroid/util/DisplayMetrics;)V")
	if err != nil {
		return err
	}
	C.realMetrics(e.raw, C.uintptr_t(d), method, C.uintptr_t(m))
	return e.check("getRealMetrics")
}
func (e env) field(m a.Ref, name string) (int32, error) {
	key, free := cstr(name)
	defer free()
	n := C.field(e.raw, C.uintptr_t(m), key)
	return int32(n), e.check(name)
}
func (e env) WidthPixels(m a.Ref) (int32, error)  { return e.field(m, "widthPixels") }
func (e env) HeightPixels(m a.Ref) (int32, error) { return e.field(m, "heightPixels") }

// A borrowed intent never escapes the UI callback. Copy UTF-16 before
// leaving the local frame, including non-BMP text and embedded NULs.
func (e env) stringValue(s a.Ref) string {
	text, _ := e.readString(s)
	return text
}

// jni-rs uses JavaStr::to_bytes for request headers. Preserve JNI modified
// UTF-8 here, while page URLs and IPC payloads use decoded Java text.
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
