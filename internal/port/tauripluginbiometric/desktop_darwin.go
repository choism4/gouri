//go:build darwin && !ios

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-biometric 2.5.0, src/desktop.rs.

package tauripluginbiometric

import (
	"sync"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

// LAPublicDefines.h. The default policy must not accept a device password.
const (
	biometricsOnly = 1
	deviceOwner    = 2
)

var laClass = sync.OnceValue(func() pureobjc.ID {
	const path = "/System/Library/Frameworks/LocalAuthentication.framework/LocalAuthentication"
	if _, err := purego.Dlopen(path, purego.RTLD_LAZY|purego.RTLD_LOCAL); err != nil {
		return 0
	}
	return pureobjc.ID(objc.Class("LAContext"))
})

func canEvaluate(context pureobjc.ID) *failure {
	if context == 0 {
		return &failure{Message: "LocalAuthentication unavailable", Code: notAvailable}
	}
	var problem pureobjc.ID
	if pureobjc.Send[bool](context, objc.Sel("canEvaluatePolicy:error:"), biometricsOnly, &problem) {
		return nil
	}
	e := laFailure(problem)
	if e.Code == "" || problem == 0 {
		e.Code = notAvailable
	}
	return e
}

func (desktop) status() (result Status) {
	objc.AutoreleasePool(func() {
		context := laClass().Send(objc.Sel("new"))
		defer objc.Release(context)
		err := canEvaluate(context)
		// biometryType is populated by canEvaluatePolicy, even on failure.
		kind := convertBiometryType(pureobjc.Send[int](context, objc.Sel("biometryType")))
		if err != nil {
			result = err.unavailable(kind)
			return
		}
		result = Status{IsAvailable: true, BiometryType: BiometryType(kind)}
	})
	return result
}

func (desktop) authenticate(reason string, opts AuthOptions) *failure {
	var context pureobjc.ID
	var result <-chan *failure
	var problem *failure
	objc.AutoreleasePool(func() {
		context = laClass().Send(objc.Sel("new"))
		if err := canEvaluate(context); err != nil && (context == 0 || !opts.AllowDeviceCredential) {
			err.unavailableDevice = true
			problem = err
			return
		}
		// LAContext raises an Objective-C exception on an empty localizedReason.
		if reason == "" {
			problem = &failure{Message: "A non-empty authentication reason is required", Code: "authenticationFailed"}
			return
		}
		policy := configure(context, opts)
		reply, ch := authenticationReply()
		defer reply.Release()
		result = ch
		context.Send(objc.Sel("evaluatePolicy:localizedReason:reply:"), policy, objc.NSString(reason), reply)
	})
	// Keep this request's context alive until the framework replies, but
	// leave the autorelease pool before waiting so the OS thread is free.
	defer objc.AutoreleasePool(func() { objc.Release(context) })
	if problem != nil {
		return problem
	}
	return <-result
}

func configure(context pureobjc.ID, opts AuthOptions) int {
	if title := opts.FallbackTitle; title != nil {
		var value pureobjc.ID
		if *title != "" || !opts.AllowDeviceCredential {
			value = objc.NSString(*title)
		}
		context.Send(objc.Sel("setLocalizedFallbackTitle:"), value)
	}
	if opts.CancelTitle != nil {
		context.Send(objc.Sel("setLocalizedCancelTitle:"), objc.NSString(*opts.CancelTitle))
	}
	objc.SendVoidWithFloat64(context, objc.Sel("setTouchIDAuthenticationAllowableReuseDuration:"), 0)
	if opts.AllowDeviceCredential {
		return deviceOwner
	}
	return biometricsOnly
}

func authenticationReply() (pureobjc.Block, <-chan *failure) {
	result := make(chan *failure, 1)
	reply := pureobjc.NewBlock(func(_ pureobjc.Block, success bool, problem pureobjc.ID) {
		var err *failure
		if !success {
			objc.AutoreleasePool(func() { err = laFailure(problem) })
		}
		result <- err
	})
	return reply, result
}

func laFailure(problem pureobjc.ID) *failure {
	if problem == 0 {
		return &failure{Message: "Unknown error", Code: "authenticationFailed"}
	}
	code := pureobjc.Send[int](problem, objc.Sel("code"))
	return &failure{Message: objc.NSErrorString(problem), Code: mapLAErrorCode(code)}
}

func convertBiometryType(kind int) uint8 {
	switch kind {
	case 1, 2:
		return uint8(kind) // Touch ID, Face ID
	default:
		return 0
	}
}

func mapLAErrorCode(code int) string {
	switch code {
	case -1:
		return "authenticationFailed"
	case -2:
		return "userCancel"
	case -3:
		return "userFallback"
	case -4:
		return "systemCancel"
	case -5:
		return "passcodeNotSet"
	case -6:
		return notAvailable
	case -7:
		return "biometryNotEnrolled"
	case -8:
		return "biometryLockout"
	case -9:
		return "appCancel"
	case -10:
		return "invalidContext"
	case -1004:
		return "notInteractive"
	default:
		return ""
	}
}
