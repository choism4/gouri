// Android JNI calls for wry. Only jvalue construction and JNI table calls use C.
package main

/*
#include <jni.h>
#include <stdint.h>
static uintptr_t makeObject(JNIEnv *e, uintptr_t cls, const char *sig, uintptr_t x, uintptr_t y, uintptr_t z) {
 jmethodID m=(*e)->GetMethodID(e,(jclass)cls,"<init>",sig);
 if (!m) return 0;
 jvalue args[]={{.l=(jobject)x},{.l=(jobject)y},{.l=(jobject)z}};
 return (uintptr_t)(*e)->NewObjectA(e,(jclass)cls,m,args);
}
static uintptr_t invokeWeb(JNIEnv *e, uintptr_t r, jmethodID m, char kind, char arg, jint i, uintptr_t x, uintptr_t y, uintptr_t z, uintptr_t w) {
 jvalue args[]={{.l=(jobject)x},{.l=(jobject)y},{.l=(jobject)z},{.l=(jobject)w}};
 if(arg=='Z') args[0].z=(jboolean)i;
 if(arg=='I') args[0].i=i;
 switch(kind){
 case 'V': (*e)->CallVoidMethodA(e,(jobject)r,m,args);return 0;
 case 'Z': return (*e)->CallBooleanMethodA(e,(jobject)r,m,args);
 case 'I': return (*e)->CallIntMethodA(e,(jobject)r,m,args);
 default: return (uintptr_t)(*e)->CallObjectMethodA(e,(jobject)r,m,args);
 }
}
static uintptr_t text16(JNIEnv *e,jchar *s,int n){return (uintptr_t)(*e)->NewString(e,s,n);}
static uintptr_t stringsArray(JNIEnv *e,int n){
 jclass c=(*e)->FindClass(e,"java/lang/String");
 return c?(uintptr_t)(*e)->NewObjectArray(e,n,c,NULL):0;
}
static void putString(JNIEnv *e,uintptr_t arr,int i,uintptr_t str){
 (*e)->SetObjectArrayElement(e,(jobjectArray)arr,i,(jstring)str);
 (*e)->DeleteLocalRef(e,(jstring)str);
}
static uintptr_t hashClass(JNIEnv *e){return (uintptr_t)(*e)->FindClass(e,"java/util/HashMap");}
static void debugging(JNIEnv *e,uintptr_t c,int b){
 jmethodID m=(*e)->GetStaticMethodID(e,(jclass)c,"setWebContentsDebuggingEnabled","(Z)V");
 if(m) (*e)->CallStaticVoidMethod(e,(jclass)c,m,b);
}
*/
import "C"
import (
	"errors"
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	w "github.com/choism4/gouri/internal/port/wry/android"
	"strings"
	"unicode/utf16"
	"unsafe"
)

type webEnv struct{ env }

func webRef(r a.Ref, err error) (w.Ref, error) { return w.Ref(r), err }
func (e webEnv) Global(r w.Ref) (w.Ref, error) { return webRef(e.env.Global(a.Ref(r))) }
func (e webEnv) Local(r w.Ref) (w.Ref, error)  { return webRef(e.env.Local(a.Ref(r))) }
func (e webEnv) DeleteGlobal(r w.Ref)          { e.env.DeleteGlobal(a.Ref(r)) }
func (e webEnv) AppClass(r w.Ref, name string) (w.Ref, error) {
	return webRef(e.env.AppClass(a.Ref(r), name))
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
			value, err := e.String(v)
			if err != nil {
				return err
			}
			_, err = e.Call(r, "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;", w.Arg{Object: key}, w.Arg{Object: value})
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
