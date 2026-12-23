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
 return c ? (*e)->GetMethodID(e,c,n,s) : NULL;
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
int exerciseThread(JavaVM *);
*/
import "C"

import (
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"unsafe"

	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
)

type env struct{ raw *C.JNIEnv }

var globals atomic.Int32
var javaVM atomic.Pointer[C.JavaVM]

func (e env) check(op string) error {
	if C.clearException(e.raw) != 0 {
		return fmt.Errorf("Java exception in %s", op)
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
	return e.ref("NewLocalRef", C.local(e.raw, C.uintptr_t(r)))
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

// Fixture hooks. A2 supplies the real looper and intent handler.
type hooks struct{}

func (hooks) First() {}
func (hooks) Setup(id a.ActivityID, activity a.Ref) {
	err := withEnv(javaVM.Load(), func(e env, attached bool) error {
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
func (hooks) Intent(a.Ref) {}
func (hooks) Lifecycle(_ a.ActivityID, kind string) {
	if kind == "resume" || kind == "pause" {
		logLine("Probe", kind)
	}
}

var packageName string
var glue = a.New(packageName, hooks{})

func (e env) dispatch(op string, r a.Ref, focus bool) error {
	switch op {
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
	if err != nil {
		return err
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
	case "onDestroy":
		m, err := e.method(r, "isChangingConfigurations", "()Z")
		if err != nil {
			return err
		}
		changing := C.boolCall(e.raw, C.uintptr_t(r), m)
		if err = e.check(op); err != nil {
			return err
		}
		glue.OnDestroy(e, id, changing != 0)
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

func protect(run func() error) (status C.int) {
	defer func() {
		if recover() != nil {
			status = -2
		}
	}()
	if err := run(); err != nil {
		logLine("A1", err.Error())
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
