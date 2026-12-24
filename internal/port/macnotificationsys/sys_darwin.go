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
	macNotifyMu          sync.Mutex
	fakeBundleIdentifier string
	bundleHookInstalled  bool

	coreServicesOnce           sync.Once
	coreServicesLoaded         bool
	lsCopyAppURLsForBundleID   func(bundleID uintptr, errPtr uintptr) uintptr
	cfRelease                  func(cf uintptr)
	cfRunLoopGetMain           func() uintptr
	cfRunLoopWakeUp            func(rl uintptr)
	objcGetClass               func(name string) uintptr
	classGetInstanceMethod     func(cls uintptr, sel pureobjc.SEL) uintptr
	classAddMethod             func(cls uintptr, sel pureobjc.SEL, imp uintptr, types string) bool
	methodExchangeImps         func(m1, m2 uintptr)
	methodGetImplementation    func(m uintptr) uintptr
	methodGetTypeEncoding      func(m uintptr) uintptr
	origBundleIdentifierIMP    func(self pureobjc.ID, sel pureobjc.SEL) pureobjc.ID
	delegateOnce               sync.Once
	sharedDelegate             pureobjc.ID
	nsMainBundleOnce           sync.Once
	nsMainBundleID             pureobjc.ID
	pendingDismissalsMu        sync.Mutex
	pendingDismissals          = make(map[[16]byte]time.Time)
	dismissLoopRunning         bool
	dismissPollInFlight        bool
	defaultSoundNameOnce       sync.Once
	defaultSoundNameVal        pureobjc.ID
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
		purego.RegisterLibFunc(&objcGetClass, libObjc, "objc_getClass")
		purego.RegisterLibFunc(&classGetInstanceMethod, libObjc, "class_getInstanceMethod")
		purego.RegisterLibFunc(&classAddMethod, libObjc, "class_addMethod")
		purego.RegisterLibFunc(&methodExchangeImps, libObjc, "method_exchangeImplementations")
		purego.RegisterLibFunc(&methodGetImplementation, libObjc, "method_getImplementation")
		purego.RegisterLibFunc(&methodGetTypeEncoding, libObjc, "method_getTypeEncoding")
		coreServicesLoaded = true
	})
	return coreServicesLoaded
}

func nsUserNotificationDefaultSoundName() pureobjc.ID {
	defaultSoundNameOnce.Do(func() {
		if fn, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err == nil {
			if sym, serr := purego.Dlsym(fn, "NSUserNotificationDefaultSoundName"); serr == nil && sym != 0 {
				defaultSoundNameVal = *(*pureobjc.ID)(unsafe.Pointer(sym))
			}
		}
	})
	return defaultSoundNameVal
}

func mainBundle() pureobjc.ID {
	nsMainBundleOnce.Do(func() {
		cls := objc.Class("NSBundle")
		if cls != 0 {
			nsMainBundleID = pureobjc.ID(cls).Send(objc.Sel("mainBundle"))
		}
	})
	return nsMainBundleID
}

// installNSBundleHook swizzles -[NSBundle bundleIdentifier] to match notify.h.
func installNSBundleHook() bool {
	macNotifyMu.Lock()
	defer macNotifyMu.Unlock()
	if bundleHookInstalled {
		return true
	}
	if !loadCoreServicesAndRuntime() {
		return false
	}
	cls := objcGetClass("NSBundle")
	if cls == 0 {
		return false
	}
	origSel := objc.Sel("bundleIdentifier")
	origMethod := classGetInstanceMethod(cls, origSel)
	if origMethod == 0 {
		return false
	}
	origIMP := methodGetImplementation(origMethod)
	if origIMP == 0 {
		return false
	}
	purego.RegisterFunc(&origBundleIdentifierIMP, origIMP)
	swizzledSel := objc.Sel("__gouri_mac_notification_bundleIdentifier")
	imp := purego.NewCallback(func(self pureobjc.ID, _ pureobjc.SEL) pureobjc.ID {
		if self == mainBundle() {
			macNotifyMu.Lock()
			id := fakeBundleIdentifier
			macNotifyMu.Unlock()
			if id == "" {
				id = "com.apple.Terminal"
			}
			return objc.NSString(id)
		}
		return origBundleIdentifierIMP(self, origSel)
	})
	if !classAddMethod(cls, swizzledSel, imp, "@@:") {
		return false
	}
	swizzledMethod := classGetInstanceMethod(cls, swizzledSel)
	if swizzledMethod == 0 {
		return false
	}
	methodExchangeImps(origMethod, swizzledMethod)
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
		scriptSrc := fmt.Sprintf("get id of application %q", appName)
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
		ok = out != ""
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
			macNotifyMu.Lock()
			fakeBundleIdentifier = newBundleID
			macNotifyMu.Unlock()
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

func sysSetupDelegate() {
	if !loadCoreServicesAndRuntime() {
		return
	}
	delegateOnce.Do(func() {
		objc.AutoreleasePool(func() {
			cls, err := pureobjc.RegisterClass(
				"GouriMacNotificationCenterDelegate",
				objc.Class("NSObject"),
				nil,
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
			if err != nil {
				return
			}
			// Singleton delegate retained for the process lifetime, matching +[NotificationCenterDelegate sharedDelegate].
			sharedDelegate = pureobjc.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
			centerCls := objc.Class("NSUserNotificationCenter")
			if centerCls != 0 && sharedDelegate != 0 {
				center := pureobjc.ID(centerCls).Send(objc.Sel("defaultUserNotificationCenter"))
				if center != 0 {
					center.Send(objc.Sel("setDelegate:"), sharedDelegate)
				}
			}
		})
	})
}

func resolveAutoDismiss(id [16]byte, deliveryTimedOut bool) {
	if notificationIsDone(id) {
		return
	}
	objc.DispatchMainSync(func() {
		objc.AutoreleasePool(func() {
			if notificationIsDone(id) || (deliveryTimedOut && notificationIsDelivered(id)) {
				return
			}
			notificationAutoDismissed(id)
		})
	})
}

func watchDismissal(center pureobjc.ID, id [16]byte) {
	deadline := time.Now().Add(deliveryTimeoutSecs * time.Second)
	pendingDismissalsMu.Lock()
	pendingDismissals[id] = deadline
	start := !dismissLoopRunning
	if start {
		dismissLoopRunning = true
	}
	pendingDismissalsMu.Unlock()
	if !start {
		return
	}
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			var delivered [][16]byte
			var timedOut [][16]byte
			now := time.Now()

			pendingDismissalsMu.Lock()
			for k, dl := range pendingDismissals {
				if notificationIsDone(k) {
					delete(pendingDismissals, k)
				} else if notificationIsDelivered(k) {
					delivered = append(delivered, k)
				} else if !now.Before(dl) {
					timedOut = append(timedOut, k)
				}
			}
			if len(pendingDismissals) == 0 {
				dismissLoopRunning = false
				pendingDismissalsMu.Unlock()
				return
			}
			canPoll := !dismissPollInFlight && len(delivered) > 0
			if canPoll {
				dismissPollInFlight = true
			}
			pendingDismissalsMu.Unlock()

			for _, k := range timedOut {
				resolveAutoDismiss(k, true)
			}
			if !canPoll {
				continue
			}

			identifiers := make(map[string]struct{})
			hasSnapshot := false
			objc.AutoreleasePool(func() {
				if center == 0 {
					return
				}
				arr := center.Send(objc.Sel("deliveredNotifications"))
				if arr == 0 {
					return
				}
				hasSnapshot = true
				count := uintptr(arr.Send(objc.Sel("count")))
				for i := uintptr(0); i < count; i++ {
					n := arr.Send(objc.Sel("objectAtIndex:"), i)
					if n == 0 {
						continue
					}
					ident := n.Send(objc.Sel("identifier"))
					if ident != 0 {
						identifiers[objc.GoString(ident)] = struct{}{}
					}
				}
			})

			pendingDismissalsMu.Lock()
			dismissPollInFlight = false
			pendingDismissalsMu.Unlock()

			if !hasSnapshot {
				continue
			}
			for _, k := range delivered {
				if _, ok := identifiers[uuidStringFromBytes(k)]; !ok {
					resolveAutoDismiss(k, false)
				}
			}
		}
	}()
}

func isMainThread() bool {
	nsThreadCls := objc.Class("NSThread")
	if nsThreadCls == 0 {
		return false
	}
	return pureobjc.ID(nsThreadCls).Send(objc.Sel("isMainThread")) != 0
}

func spinMainRunLoopUntil(step time.Duration) {
	nsRunLoopCls := objc.Class("NSRunLoop")
	nsDateCls := objc.Class("NSDate")
	if nsRunLoopCls == 0 || nsDateCls == 0 {
		time.Sleep(step)
		return
	}
	objc.AutoreleasePool(func() {
		rl := pureobjc.ID(nsRunLoopCls).Send(objc.Sel("currentRunLoop"))
		date := pureobjc.ID(nsDateCls).Send(objc.Sel("dateWithTimeIntervalSinceNow:"), step.Seconds())
		if rl != 0 && date != 0 {
			rl.Send(objc.Sel("runUntilDate:"), date)
		}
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
			if isMainThread() {
				deadline := time.Now().Add(deliveryTimeoutSecs * time.Second)
				for !notificationIsDelivered(id) && time.Now().Before(deadline) {
					spinMainRunLoopUntil(50 * time.Millisecond)
				}
			} else {
				waitForDelivery(id)
			}
		}
		return
	}

	watchDismissal(center, id)
	if isMainThread() {
		for !notificationIsDone(id) {
			spinMainRunLoopUntil(100 * time.Millisecond)
		}
	} else {
		waitForNotification(id)
	}
}
