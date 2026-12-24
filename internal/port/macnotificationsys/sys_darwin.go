//go:build darwin && !ios

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from mac-notification-sys 0.6.16, objc/notify.h and objc/notify.m.

package macnotificationsys

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsUserNotificationActivationTypeNone                  uintptr = 0
	nsUserNotificationActivationTypeContentsClicked       uintptr = 1
	nsUserNotificationActivationTypeActionButtonClicked   uintptr = 2
	nsUserNotificationActivationTypeReplied               uintptr = 3
	nsUserNotificationActivationTypeAdditionalActionClick uintptr = 4
)

var (
	coreServicesOnce         sync.Once
	coreServicesLoaded       bool
	lsCopyAppURLsForBundleID func(bundleID uintptr, errPtr uintptr) uintptr
	cfRelease                func(cf uintptr)
	cfRunLoopGetMain         func() uintptr
	cfRunLoopWakeUp          func(rl uintptr)
	cfRunLoopPerformBlock    func(rl uintptr, mode uintptr, block pureobjc.Block)
	cfRunLoopDefaultMode     uintptr
	objcGetClass             func(name string) uintptr
	classGetInstanceMethod   func(cls uintptr, sel pureobjc.SEL) uintptr
	classAddMethod           func(cls uintptr, sel pureobjc.SEL, imp uintptr, types string) bool
	methodExchangeImps       func(m1, m2 uintptr)
	methodGetImplementation  func(m uintptr) uintptr

	// fakeBundleIdentifier and defaultBundleIdentifier are NSStrings that are never released.
	// __bundleIdentifier runs on any thread.
	fakeBundleIdentifier    atomic.Uintptr
	defaultBundleIdentifier atomic.Uintptr
	bundleHookMu            sync.Mutex
	bundleHookInstalled     bool
	origBundleIdentifierIMP func(self pureobjc.ID, sel pureobjc.SEL) pureobjc.ID

	delegateOnce         sync.Once
	sharedDelegate       pureobjc.ID
	defaultSoundNameOnce sync.Once
	defaultSoundNameVal  pureobjc.ID
)

func loadCoreServicesAndRuntime() bool {
	if err := objc.LoadFrameworks(); err != nil {
		return false
	}
	coreServicesOnce.Do(func() {
		cs, err := purego.Dlopen("/System/Library/Frameworks/CoreServices.framework/CoreServices", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			return
		}
		libObjc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&lsCopyAppURLsForBundleID, cs, "LSCopyApplicationURLsForBundleIdentifier")
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
		purego.RegisterLibFunc(&cfRunLoopGetMain, cf, "CFRunLoopGetMain")
		purego.RegisterLibFunc(&cfRunLoopWakeUp, cf, "CFRunLoopWakeUp")
		purego.RegisterLibFunc(&cfRunLoopPerformBlock, cf, "CFRunLoopPerformBlock")
		mode, err := purego.Dlsym(cf, "kCFRunLoopDefaultMode")
		if err != nil {
			return
		}
		cfRunLoopDefaultMode = **(**uintptr)(unsafe.Pointer(&mode)) // the symbol is a CFStringRef
		purego.RegisterLibFunc(&objcGetClass, libObjc, "objc_getClass")
		purego.RegisterLibFunc(&classGetInstanceMethod, libObjc, "class_getInstanceMethod")
		purego.RegisterLibFunc(&classAddMethod, libObjc, "class_addMethod")
		purego.RegisterLibFunc(&methodExchangeImps, libObjc, "method_exchangeImplementations")
		purego.RegisterLibFunc(&methodGetImplementation, libObjc, "method_getImplementation")
		coreServicesLoaded = true
	})
	return coreServicesLoaded
}

func nsUserNotificationDefaultSoundName() pureobjc.ID {
	defaultSoundNameOnce.Do(func() {
		if fn, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err == nil {
			if sym, serr := purego.Dlsym(fn, "NSUserNotificationDefaultSoundName"); serr == nil && sym != 0 {
				defaultSoundNameVal = **(**pureobjc.ID)(unsafe.Pointer(&sym))
			}
		}
	})
	return defaultSoundNameVal
}

func mainBundle() pureobjc.ID {
	return pureobjc.ID(objc.Class("NSBundle")).Send(objc.Sel("mainBundle"))
}

// bundleIdentifier is -[NSBundle __bundleIdentifier] of notify.h.
func bundleIdentifier(self pureobjc.ID, _ pureobjc.SEL) pureobjc.ID {
	if self == mainBundle() {
		if fake := fakeBundleIdentifier.Load(); fake != 0 {
			return pureobjc.ID(fake)
		}
		return pureobjc.ID(defaultBundleIdentifier.Load())
	}
	return origBundleIdentifierIMP(self, objc.Sel("bundleIdentifier"))
}

// installNSBundleHook is installNSBundleHook of notify.h. The category method is added at run
// time, under a name of its own. A second call does nothing: upstream allows only one.
func installNSBundleHook() bool {
	bundleHookMu.Lock()
	defer bundleHookMu.Unlock()
	if bundleHookInstalled {
		return true
	}
	cls := objcGetClass("NSBundle")
	if cls == 0 {
		return false
	}
	origMethod := classGetInstanceMethod(cls, objc.Sel("bundleIdentifier"))
	if origMethod == 0 {
		return false
	}
	purego.RegisterFunc(&origBundleIdentifierIMP, methodGetImplementation(origMethod))
	defaultBundleIdentifier.Store(uintptr(objc.Retain(objc.NSString("com.apple.Terminal"))))
	swizzledSel := objc.Sel("__gouri_mac_notification_bundleIdentifier")
	if !classAddMethod(cls, swizzledSel, purego.NewCallback(bundleIdentifier), "@@:") {
		return false
	}
	methodExchangeImps(origMethod, classGetInstanceMethod(cls, swizzledSel))
	bundleHookInstalled = true
	return true
}

func sysGetBundleIdentifier(appName string) (string, bool) {
	if !loadCoreServicesAndRuntime() {
		return "", false
	}
	var out string
	var ok bool
	objc.AutoreleasePool(func() {
		scriptSrc := fmt.Sprintf("get id of application \"%s\"", appName)
		scriptCls := objc.Class("NSAppleScript")
		if scriptCls == 0 {
			return
		}
		// alloc/init owned locally; released at end of block.
		script := pureobjc.ID(scriptCls).Send(objc.Sel("alloc")).Send(objc.Sel("initWithSource:"), objc.NSString(scriptSrc))
		if script == 0 {
			return
		}
		defer objc.Release(script)
		desc := script.Send(objc.Sel("executeAndReturnError:"), uintptr(0))
		if desc == 0 {
			return
		}
		strVal := desc.Send(objc.Sel("stringValue"))
		if strVal == 0 {
			return
		}
		out = objc.GoString(strVal)
		ok = true
	})
	return out, ok
}

func sysSetApplication(newBundleID string) bool {
	if !loadCoreServicesAndRuntime() {
		return false
	}
	ok := false
	objc.AutoreleasePool(func() {
		if !installNSBundleHook() {
			return
		}
		nsID := objc.NSString(newBundleID)
		apps := lsCopyAppURLsForBundleID(uintptr(nsID), 0)
		if apps != 0 {
			cfRelease(apps)
			fakeBundleIdentifier.Store(uintptr(objc.Retain(nsID)))
			ok = true
		}
	})
	return ok
}

func uuidBytesFromNotification(n pureobjc.ID) [16]byte {
	var out [16]byte
	if n == 0 {
		return out
	}
	ident := n.Send(objc.Sel("identifier"))
	if ident == 0 {
		return out
	}
	nsUUIDCls := objc.Class("NSUUID")
	if nsUUIDCls == 0 {
		return out
	}
	// alloc/init owned locally; released before returning.
	uuidObj := pureobjc.ID(nsUUIDCls).Send(objc.Sel("alloc")).Send(objc.Sel("initWithUUIDString:"), ident)
	if uuidObj == 0 {
		return out
	}
	defer objc.Release(uuidObj)
	uuidObj.Send(objc.Sel("getUUIDBytes:"), unsafe.Pointer(&out[0]))
	return out
}

func uuidStringFromBytes(b [16]byte) string {
	return fmt.Sprintf("%08X-%04X-%04X-%04X-%012X",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func getImageFromURL(raw string) pureobjc.ID {
	nsURLCls := objc.Class("NSURL")
	nsImgCls := objc.Class("NSImage")
	if nsURLCls == 0 || nsImgCls == 0 {
		return 0
	}
	imageURL := objc.NSURL(raw)
	if imageURL == 0 || objc.GoString(imageURL.Send(objc.Sel("scheme"))) == "" {
		imageURL = pureobjc.ID(nsURLCls).Send(objc.Sel("fileURLWithPath:"), objc.NSString(raw))
	}
	if imageURL == 0 {
		return 0
	}
	// Returned autoreleased so callers assign to NSUserNotification properties without leaking.
	img := pureobjc.ID(nsImgCls).Send(objc.Sel("alloc")).Send(objc.Sel("initWithContentsOfURL:"), imageURL)
	if img != 0 {
		return img.Send(objc.Sel("autorelease"))
	}
	return 0
}

// sysSetupDelegate is setupDelegate, and +[NotificationCenterDelegate sharedDelegate].
func sysSetupDelegate() {
	if !loadCoreServicesAndRuntime() {
		return
	}
	delegateOnce.Do(func() {
		objc.AutoreleasePool(func() {
			cls, err := registerDelegateClass()
			if err != nil {
				return
			}
			// The centre does not retain its delegate. Like the static of upstream this one is never released.
			sharedDelegate = pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
			center := pureobjc.ID(objc.Class("NSUserNotificationCenter")).Send(objc.Sel("defaultUserNotificationCenter"))
			center.Send(objc.Sel("setDelegate:"), sharedDelegate)
		})
	})
}

// registerDelegateClass is @implementation NotificationCenterDelegate.
var registerDelegateClass = sync.OnceValues(newDelegateClass)

func newDelegateClass() (pureobjc.Class, error) {
	// The runtime knows the protocol only if a loaded image carries it.
	var protocols []*pureobjc.Protocol
	if p := pureobjc.GetProtocol("NSUserNotificationCenterDelegate"); p != nil {
		protocols = append(protocols, p)
	}
	return pureobjc.RegisterClass(
		"GouriMacNotificationCenterDelegate",
		objc.Class("NSObject"),
		protocols,
		nil,
		[]pureobjc.MethodDef{
			{
				Cmd: objc.Sel("userNotificationCenter:didDeliverNotification:"),
				Fn: func(self pureobjc.ID, _ pureobjc.SEL, _ pureobjc.ID, notification pureobjc.ID) {
					objc.AutoreleasePool(func() {
						id := uuidBytesFromNotification(notification)
						notificationDelivered(id)
					})
				},
			},
			{
				Cmd: objc.Sel("userNotificationCenter:didActivateNotification:"),
				Fn: func(self pureobjc.ID, _ pureobjc.SEL, center pureobjc.ID, notification pureobjc.ID) {
					objc.AutoreleasePool(func() {
						id := uuidBytesFromNotification(notification)
						var activationType uint8
						var actionValue string
						var actionIdx int64 = -1
						switch uintptr(notification.Send(objc.Sel("activationType"))) {
						case nsUserNotificationActivationTypeActionButtonClicked, nsUserNotificationActivationTypeAdditionalActionClick:
							altTitles := notification.Send(objc.Sel("valueForKey:"), objc.NSString("_alternateActionButtonTitles"))
							count := uintptr(0)
							if altTitles != 0 {
								count = uintptr(altTitles.Send(objc.Sel("count")))
							}
							if count > 1 {
								altIdx := notification.Send(objc.Sel("valueForKey:"), objc.NSString("_alternateActionIndex"))
								var idx uint64
								if altIdx != 0 {
									idx = uint64(altIdx.Send(objc.Sel("unsignedLongLongValue")))
								}
								if idx == math.MaxInt64 {
									actionValue = objc.GoString(notification.Send(objc.Sel("actionButtonTitle")))
								} else if idx < uint64(count) {
									actionValue = objc.GoString(altTitles.Send(objc.Sel("objectAtIndex:"), uintptr(idx)))
									actionIdx = int64(idx)
								}
							} else {
								actionValue = objc.GoString(notification.Send(objc.Sel("actionButtonTitle")))
							}
							activationType = 1
						case nsUserNotificationActivationTypeContentsClicked:
							activationType = 2
						case nsUserNotificationActivationTypeReplied:
							activationType = 3
							resp := notification.Send(objc.Sel("response"))
							if resp != 0 {
								actionValue = objc.GoString(resp.Send(objc.Sel("string")))
							}
						case nsUserNotificationActivationTypeNone:
						}
						notificationActivated(id, activationType, actionValue, actionIdx)
						if center != 0 {
							center.Send(objc.Sel("removeDeliveredNotification:"), notification)
						}
					})
				},
			},
			{
				Cmd: objc.Sel("userNotificationCenter:didDismissAlert:"),
				Fn: func(self pureobjc.ID, _ pureobjc.SEL, center pureobjc.ID, notification pureobjc.ID) {
					objc.AutoreleasePool(func() {
						id := uuidBytesFromNotification(notification)
						title := objc.GoString(notification.Send(objc.Sel("otherButtonTitle")))
						notificationDismissed(id, title)
						if center != 0 {
							center.Send(objc.Sel("removeDeliveredNotification:"), notification)
						}
					})
				},
			},
		},
	)
}

// resolveAutoDismiss lets an action or a dismissal that is already queued win over a missing
// notification. It runs on the main thread.
func resolveAutoDismiss(id [16]byte, deliveryTimedOut bool) {
	if notificationIsDone(id) {
		return
	}
	// Drain delegate messages already queued on this run loop, then re-check.
	spinRunLoop(0)
	if notificationIsDone(id) || (deliveryTimedOut && notificationIsDelivered(id)) {
		return
	}
	notificationAutoDismissed(id)
}

// performOnMainRunLoop is not a main queue dispatch: a synchronous send can spin a nested run loop
// on the main thread, and a block of the run loop runs even inside a callback of the main queue.
func performOnMainRunLoop(fn func()) {
	loop := cfRunLoopGetMain()
	block := pureobjc.NewBlock(func(pureobjc.Block) { objc.AutoreleasePool(fn) })
	defer block.Release() // the run loop has its own reference
	cfRunLoopPerformBlock(loop, cfRunLoopDefaultMode, block)
	cfRunLoopWakeUp(loop)
}

// The timer, the delivery deadlines and the in-flight flag are owned by the main thread.
var (
	pendingDismissals   = make(map[[16]byte]time.Time)
	dismissTimer        pureobjc.ID
	dismissPollInFlight bool
)

func pollDismissals(center pureobjc.ID) {
	var delivered, timedOut [][16]byte
	for id, deadline := range pendingDismissals {
		if notificationIsDone(id) {
			delete(pendingDismissals, id)
		} else if notificationIsDelivered(id) {
			delivered = append(delivered, id)
		} else if !time.Now().Before(deadline) {
			timedOut = append(timedOut, id)
		}
	}
	if len(pendingDismissals) == 0 {
		dismissTimer.Send(objc.Sel("invalidate"))
		objc.Release(dismissTimer)
		dismissTimer = 0
	}
	if len(timedOut) > 0 {
		performOnMainRunLoop(func() {
			for _, id := range timedOut {
				resolveAutoDismiss(id, true)
			}
		})
	}
	if dismissPollInFlight || len(delivered) == 0 {
		return
	}

	// The legacy center is thread-safe. Fetch one snapshot off the main thread and apply it only
	// to the UUIDs whose delivery was confirmed before the query.
	dismissPollInFlight = true
	go func() {
		identifiers, hasSnapshot := deliveredIdentifiers(center)
		performOnMainRunLoop(func() {
			dismissPollInFlight = false
			if !hasSnapshot {
				return
			}
			for _, id := range delivered {
				if !identifiers[uuidStringFromBytes(id)] {
					resolveAutoDismiss(id, false)
				}
			}
		})
	}()
}

func deliveredIdentifiers(center pureobjc.ID) (identifiers map[string]bool, ok bool) {
	objc.AutoreleasePool(func() {
		notifications := center.Send(objc.Sel("deliveredNotifications"))
		if notifications == 0 {
			return
		}
		ok = true
		identifiers = make(map[string]bool)
		count := uintptr(notifications.Send(objc.Sel("count")))
		for i := uintptr(0); i < count; i++ {
			identifier := notifications.Send(objc.Sel("objectAtIndex:"), i).Send(objc.Sel("identifier"))
			if identifier != 0 {
				identifiers[objc.GoString(identifier)] = true
			}
		}
	})
	return identifiers, ok
}

func watchDismissal(center pureobjc.ID, id [16]byte) {
	deadline := time.Now().Add(deliveryTimeoutSecs * time.Second)
	registerWait := func() {
		pendingDismissals[id] = deadline
		if dismissTimer != 0 {
			return
		}
		block := pureobjc.NewBlock(func(pureobjc.Block, pureobjc.ID) {
			objc.AutoreleasePool(func() { pollDismissals(center) })
		})
		defer block.Release() // the timer has its own reference
		dismissTimer = objc.Retain(pureobjc.ID(objc.Class("NSTimer")).Send(
			objc.Sel("timerWithTimeInterval:repeats:block:"), 0.5, true, block))
		dismissTimer.Send(objc.Sel("setTolerance:"), 0.1) // let the OS coalesce wakeups
		loop := pureobjc.ID(objc.Class("NSRunLoop")).Send(objc.Sel("mainRunLoop"))
		loop.Send(objc.Sel("addTimer:forMode:"), dismissTimer, pureobjc.ID(cfRunLoopDefaultMode))
	}
	if objc.IsMainThread() {
		objc.AutoreleasePool(registerWait)
	} else {
		performOnMainRunLoop(registerWait)
	}
}

// spinRunLoop is [[NSRunLoop currentRunLoop] runUntilDate:].
func spinRunLoop(step time.Duration) {
	objc.AutoreleasePool(func() {
		date := pureobjc.ID(objc.Class("NSDate")).Send(objc.Sel("dateWithTimeIntervalSinceNow:"), step.Seconds())
		loop := pureobjc.ID(objc.Class("NSRunLoop")).Send(objc.Sel("currentRunLoop"))
		loop.Send(objc.Sel("runUntilDate:"), date)
	})
}

func sysSendNotification(title, subtitle, message string, options map[string]string, id [16]byte, shouldWait bool) {
	if !loadCoreServicesAndRuntime() {
		return
	}
	var center pureobjc.ID
	var isScheduled bool
	objc.AutoreleasePool(func() {
		centerCls := objc.Class("NSUserNotificationCenter")
		notifCls := objc.Class("NSUserNotification")
		if centerCls == 0 || notifCls == 0 {
			return
		}
		center = pureobjc.ID(centerCls).Send(objc.Sel("defaultUserNotificationCenter"))
		if center == 0 {
			return
		}
		// alloc/init owned locally; released at end of block after delivery/scheduling.
		userNotif := pureobjc.ID(notifCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
		if userNotif == 0 {
			return
		}
		defer objc.Release(userNotif)

		userNotif.Send(objc.Sel("setIdentifier:"), objc.NSString(uuidStringFromBytes(id)))
		userNotif.Send(objc.Sel("setTitle:"), objc.NSString(title))
		if subtitle != "" {
			userNotif.Send(objc.Sel("setSubtitle:"), objc.NSString(subtitle))
		}
		userNotif.Send(objc.Sel("setInformativeText:"), objc.NSString(message))

		if sound := options["sound"]; sound != "" {
			if sound == "NSUserNotificationDefaultSoundName" {
				if def := nsUserNotificationDefaultSoundName(); def != 0 {
					userNotif.Send(objc.Sel("setSoundName:"), def)
				}
			} else {
				userNotif.Send(objc.Sel("setSoundName:"), objc.NSString(sound))
			}
		}

		if ds := options["deliveryDate"]; ds != "" {
			if sec, err := strconv.ParseFloat(ds, 64); err == nil {
				nsDateCls := objc.Class("NSDate")
				if nsDateCls != 0 {
					date := pureobjc.ID(nsDateCls).Send(objc.Sel("dateWithTimeIntervalSince1970:"), sec)
					userNotif.Send(objc.Sel("setDeliveryDate:"), date)
					isScheduled = true
				}
			}
		}

		if mainLabel := options["mainButtonLabel"]; mainLabel != "" {
			userNotif.Send(objc.Sel("setActionButtonTitle:"), objc.NSString(mainLabel))
			userNotif.Send(objc.Sel("setHasActionButton:"), uintptr(1))
		} else {
			userNotif.Send(objc.Sel("setHasActionButton:"), uintptr(0))
		}

		nsNumberCls := objc.Class("NSNumber")
		yesNum := pureobjc.ID(0)
		noNum := pureobjc.ID(0)
		if nsNumberCls != 0 {
			yesNum = pureobjc.ID(nsNumberCls).Send(objc.Sel("numberWithBool:"), uintptr(1))
			noNum = pureobjc.ID(nsNumberCls).Send(objc.Sel("numberWithBool:"), uintptr(0))
		}

		if acts := options["actions"]; acts != "" {
			if yesNum != 0 {
				userNotif.Send(objc.Sel("setValue:forKey:"), yesNum, objc.NSString("_showsButtons"))
			}
			parts := strings.Split(acts, ",")
			if len(parts) > 1 {
				items := make([]pureobjc.ID, 0, len(parts))
				for _, p := range parts {
					items = append(items, objc.NSString(p))
				}
				if yesNum != 0 {
					userNotif.Send(objc.Sel("setValue:forKey:"), yesNum, objc.NSString("_alwaysShowAlternateActionMenu"))
				}
				userNotif.Send(objc.Sel("setValue:forKey:"), objc.NSArray(items...), objc.NSString("_alternateActionButtonTitles"))
			}
		}

		if closeLabel := options["closeButtonLabel"]; closeLabel != "" {
			if yesNum != 0 {
				userNotif.Send(objc.Sel("setValue:forKey:"), yesNum, objc.NSString("_showsButtons"))
			}
			userNotif.Send(objc.Sel("setOtherButtonTitle:"), objc.NSString(closeLabel))
		}

		if options["response"] != "" {
			userNotif.Send(objc.Sel("setHasReplyButton:"), uintptr(1))
			userNotif.Send(objc.Sel("setResponsePlaceholder:"), objc.NSString(options["mainButtonLabel"]))
		}

		if appIcon := options["appIcon"]; appIcon != "" {
			if icon := getImageFromURL(appIcon); icon != 0 {
				userNotif.Send(objc.Sel("setValue:forKey:"), icon, objc.NSString("_identityImage"))
				if noNum != 0 {
					userNotif.Send(objc.Sel("setValue:forKey:"), noNum, objc.NSString("_identityImageHasBorder"))
				}
			}
		}

		if contentImg := options["contentImage"]; contentImg != "" {
			if img := getImageFromURL(contentImg); img != 0 {
				userNotif.Send(objc.Sel("setContentImage:"), img)
			}
		}

		if isScheduled {
			center.Send(objc.Sel("scheduleNotification:"), userNotif)
		} else {
			center.Send(objc.Sel("deliverNotification:"), userNotif)
		}
	})

	if !shouldWait {
		if !isScheduled {
			if objc.IsMainThread() {
				deadline := time.Now().Add(deliveryTimeoutSecs * time.Second)
				for !notificationIsDelivered(id) && time.Now().Before(deadline) {
					spinRunLoop(50 * time.Millisecond)
				}
			} else {
				waitForDelivery(id)
			}
		}
		return
	}

	watchDismissal(center, id)
	if objc.IsMainThread() {
		for !notificationIsDone(id) {
			spinRunLoop(100 * time.Millisecond)
		}
	} else {
		waitForNotification(id)
	}
}
