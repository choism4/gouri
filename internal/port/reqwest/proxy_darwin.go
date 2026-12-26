// Copyright (c) 2023-2025 Sean McArthur
// SPDX-License-Identifier: MIT
//
// Translated from hyper-util 0.1.22, src/client/proxy/mac.rs.

//go:build !ios

package reqwest

import (
	"strconv"
	"sync"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

var systemConfiguration = sync.OnceValues(func() (f struct {
	copyProxies func(store uintptr) pureobjc.ID
}, err error) {
	lib, err := purego.Dlopen("/System/Library/Frameworks/SystemConfiguration.framework/SystemConfiguration", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return f, err
	}
	symbol, err := purego.Dlsym(lib, "SCDynamicStoreCopyProxies")
	if err == nil {
		purego.RegisterFunc(&f.copyProxies, symbol)
	}
	return f, err
})

// addSystem is mac::with_system.
func (p *proxies) addSystem() {
	f, err := systemConfiguration()
	if err != nil {
		return
	}
	objc.AutoreleasePool(func() {
		settings := f.copyProxies(0) // the default session
		if settings == 0 {
			return
		}
		defer settings.Send(objc.Sel("release")) // it is a CFDictionary, which is an NSDictionary
		if p.http == "" {
			p.http = proxySetting(settings, "HTTPEnable", "HTTPProxy", "HTTPPort")
		}
		if p.https == "" {
			p.https = proxySetting(settings, "HTTPSEnable", "HTTPSProxy", "HTTPSPort")
		}
	})
}

func proxySetting(settings pureobjc.ID, enabled, host, port string) string {
	find := func(key, class string) pureobjc.ID {
		value := settings.Send(objc.Sel("objectForKey:"), objc.NSString(key))
		if value == 0 || !objc.SendBoolWithID(value, objc.Sel("isKindOfClass:"), pureobjc.ID(objc.Class(class))) {
			return 0
		}
		return value
	}
	number := func(key string) (int32, bool) {
		value := find(key, "NSNumber")
		if value == 0 {
			return 0, false
		}
		return pureobjc.Send[int32](value, objc.Sel("intValue")), true
	}
	if on, _ := number(enabled); on != 1 {
		return ""
	}
	name := find(host, "NSString")
	if name == 0 {
		return ""
	}
	if n, ok := number(port); ok {
		return objc.GoString(name) + ":" + strconv.Itoa(int(n))
	}
	return objc.GoString(name)
}
