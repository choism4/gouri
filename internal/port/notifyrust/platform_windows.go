//go:build windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/windows.rs.

package notifyrust

import (
	"fmt"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	// PowerShell AppUserModelID used as default by winrt-notification.
	powershellAppID = `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe`

	roInitMultithreaded = 1
)

var (
	combaseDLL                 = syscall.NewLazyDLL("combase.dll")
	procRoInitialize           = combaseDLL.NewProc("RoInitialize")
	procRoGetActivationFactory = combaseDLL.NewProc("RoGetActivationFactory")
	procWindowsCreateString    = combaseDLL.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combaseDLL.NewProc("WindowsDeleteString")
)

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// IUnknown: QueryInterface(0), AddRef(1), Release(2)
// IInspectable: GetIids(3), GetRuntimeClassName(4), GetTrustLevel(5)
var (
	iidToastNotificationManagerStatics = winGUID{0x50AC103F, 0xD235, 0x4598, [8]byte{0xBB, 0xEF, 0x98, 0xFE, 0x4D, 0x1A, 0x3A, 0xD4}}
	iidToastNotificationFactory        = winGUID{0x04124B20, 0x82C6, 0x4229, [8]byte{0xB1, 0x09, 0xFD, 0x9E, 0xD4, 0x66, 0x2B, 0x53}}
	iidXmlDocument                     = winGUID{0xF7F3A506, 0x1E87, 0x42D6, [8]byte{0xBC, 0xFB, 0xB8, 0xC8, 0x09, 0xFA, 0x54, 0x94}}
	iidXmlDocumentIO                   = winGUID{0x6CD0E74E, 0xEE65, 0x4489, [8]byte{0x9E, 0xBF, 0xCA, 0x43, 0xE8, 0x7B, 0xA6, 0x37}}
	iidActivationFactory               = winGUID{0x00000035, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
)

func comVtbl(obj uintptr, idx uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	return *(*uintptr)(unsafe.Add(unsafe.Pointer(vtbl), idx*unsafe.Sizeof(uintptr(0))))
}

func comRelease(obj uintptr) {
	if obj != 0 {
		_, _, _ = syscall.SyscallN(comVtbl(obj, 2), obj)
	}
}

func comQI(obj uintptr, iid *winGUID) (uintptr, int32) {
	var out uintptr
	hr, _, _ := syscall.SyscallN(comVtbl(obj, 0), obj, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, int32(hr)
}

func newHString(s string) (uintptr, error) {
	u := utf16.Encode([]rune(s))
	var ptr *uint16
	if len(u) > 0 {
		ptr = &u[0]
	}
	var hstr uintptr
	hr, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(ptr)), uintptr(len(u)), uintptr(unsafe.Pointer(&hstr)))
	if int32(hr) < 0 {
		return 0, fmt.Errorf("WindowsCreateString failed: 0x%08x", uint32(hr))
	}
	return hstr, nil
}

func deleteHString(h uintptr) {
	if h != 0 {
		_, _, _ = procWindowsDeleteString.Call(h)
	}
}

func escapeToastXML(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func buildToastXML(n *Notification) string {
	var b strings.Builder
	duration := "short"
	switch n.TimeoutVal.Kind {
	case TimeoutNever:
		duration = "long"
	case TimeoutMilliseconds:
		if n.TimeoutVal.MS >= 25000 {
			duration = "long"
		}
	}
	b.WriteString(`<toast duration="`)
	b.WriteString(duration)
	b.WriteString(`"`)
	if n.UrgencyVal != nil && *n.UrgencyVal == UrgencyCritical {
		b.WriteString(` scenario="reminder"`)
	}
	b.WriteString(`><visual><binding template="ToastGeneric">`)
	if n.PathToImage != nil && *n.PathToImage != "" {
		b.WriteString(`<image placement="inline" src="`)
		b.WriteString(escapeToastXML(*n.PathToImage))
		b.WriteString(`" alt=""/>`)
	}
	b.WriteString(`<text>`)
	b.WriteString(escapeToastXML(n.SummaryText))
	b.WriteString(`</text>`)
	subtitle := ""
	if n.SubtitleText != nil {
		subtitle = *n.SubtitleText
	}
	if subtitle != "" {
		b.WriteString(`<text>`)
		b.WriteString(escapeToastXML(subtitle))
		b.WriteString(`</text>`)
	}
	b.WriteString(`<text>`)
	b.WriteString(escapeToastXML(n.BodyText))
	b.WriteString(`</text></binding></visual>`)
	if len(n.Actions) >= 2 {
		b.WriteString(`<actions>`)
		for i := 0; i+1 < len(n.Actions); i += 2 {
			b.WriteString(`<action content="`)
			b.WriteString(escapeToastXML(n.Actions[i+1]))
			b.WriteString(`" arguments="`)
			b.WriteString(escapeToastXML(n.Actions[i]))
			b.WriteString(`"/>`)
		}
		b.WriteString(`</actions>`)
	}
	b.WriteString(`</toast>`)
	return b.String()
}

// NotificationHandle mirrors notify_rust::windows::NotificationHandle.
type NotificationHandle struct {
	notification Notification
	events       chan NotificationResponse
}

func showToastWinRT(appID, xmlText string) error {
	if err := combaseDLL.Load(); err != nil {
		return err
	}
	// RoInitialize may return S_FALSE (1) if already initialized or RPC_E_CHANGED_MODE (0x80010106)
	// if STA is already set on this thread; both allow WinRT calls to proceed.
	_, _, _ = procRoInitialize.Call(roInitMultithreaded)

	xmlClass, err := newHString("Windows.Data.Xml.Dom.XmlDocument")
	if err != nil {
		return err
	}
	defer deleteHString(xmlClass)
	var xmlFactory uintptr
	hr, _, _ := procRoGetActivationFactory.Call(xmlClass, uintptr(unsafe.Pointer(&iidActivationFactory)), uintptr(unsafe.Pointer(&xmlFactory)))
	if int32(hr) < 0 || xmlFactory == 0 {
		return fmt.Errorf("RoGetActivationFactory(XmlDocument) failed: 0x%08x", uint32(hr))
	}
	defer comRelease(xmlFactory)

	var xmlInspect uintptr
	// IActivationFactory::ActivateInstance is vtable index 6.
	hr, _, _ = syscall.SyscallN(comVtbl(xmlFactory, 6), xmlFactory, uintptr(unsafe.Pointer(&xmlInspect)))
	if int32(hr) < 0 || xmlInspect == 0 {
		return fmt.Errorf("XmlDocument ActivateInstance failed: 0x%08x", uint32(hr))
	}
	defer comRelease(xmlInspect)

	xmlDocIO, qi := comQI(xmlInspect, &iidXmlDocumentIO)
	if qi < 0 || xmlDocIO == 0 {
		return fmt.Errorf("QI(IXmlDocumentIO) failed: 0x%08x", uint32(qi))
	}
	defer comRelease(xmlDocIO)

	xmlStr, err := newHString(xmlText)
	if err != nil {
		return err
	}
	defer deleteHString(xmlStr)
	// IXmlDocumentIO::LoadXml is vtable index 6.
	hr, _, _ = syscall.SyscallN(comVtbl(xmlDocIO, 6), xmlDocIO, xmlStr)
	if int32(hr) < 0 {
		return fmt.Errorf("IXmlDocumentIO::LoadXml failed: 0x%08x", uint32(hr))
	}

	xmlDoc, qi := comQI(xmlInspect, &iidXmlDocument)
	if qi < 0 || xmlDoc == 0 {
		return fmt.Errorf("QI(IXmlDocument) failed: 0x%08x", uint32(qi))
	}
	defer comRelease(xmlDoc)

	toastClass, err := newHString("Windows.UI.Notifications.ToastNotification")
	if err != nil {
		return err
	}
	defer deleteHString(toastClass)
	var toastFactory uintptr
	hr, _, _ = procRoGetActivationFactory.Call(toastClass, uintptr(unsafe.Pointer(&iidToastNotificationFactory)), uintptr(unsafe.Pointer(&toastFactory)))
	if int32(hr) < 0 || toastFactory == 0 {
		return fmt.Errorf("RoGetActivationFactory(ToastNotification) failed: 0x%08x", uint32(hr))
	}
	defer comRelease(toastFactory)

	var toast uintptr
	// IToastNotificationFactory::CreateToastNotification is vtable index 6.
	hr, _, _ = syscall.SyscallN(comVtbl(toastFactory, 6), toastFactory, xmlDoc, uintptr(unsafe.Pointer(&toast)))
	if int32(hr) < 0 || toast == 0 {
		return fmt.Errorf("CreateToastNotification failed: 0x%08x", uint32(hr))
	}
	defer comRelease(toast)

	mgrClass, err := newHString("Windows.UI.Notifications.ToastNotificationManager")
	if err != nil {
		return err
	}
	defer deleteHString(mgrClass)
	var mgrStatics uintptr
	hr, _, _ = procRoGetActivationFactory.Call(mgrClass, uintptr(unsafe.Pointer(&iidToastNotificationManagerStatics)), uintptr(unsafe.Pointer(&mgrStatics)))
	if int32(hr) < 0 || mgrStatics == 0 {
		return fmt.Errorf("RoGetActivationFactory(ToastNotificationManager) failed: 0x%08x", uint32(hr))
	}
	defer comRelease(mgrStatics)

	appIDStr, err := newHString(appID)
	if err != nil {
		return err
	}
	defer deleteHString(appIDStr)
	var notifier uintptr
	// IToastNotificationManagerStatics::CreateToastNotifierWithId is vtable index 7.
	hr, _, _ = syscall.SyscallN(comVtbl(mgrStatics, 7), mgrStatics, appIDStr, uintptr(unsafe.Pointer(&notifier)))
	if int32(hr) < 0 || notifier == 0 {
		return fmt.Errorf("CreateToastNotifierWithId failed: 0x%08x", uint32(hr))
	}
	defer comRelease(notifier)

	// IToastNotifier::Show is vtable index 6.
	hr, _, _ = syscall.SyscallN(comVtbl(notifier, 6), notifier, toast)
	if int32(hr) < 0 {
		return fmt.Errorf("IToastNotifier::Show failed: 0x%08x", uint32(hr))
	}
	return nil
}

func showNotification(n *Notification) (*NotificationHandle, error) {
	appID := powershellAppID
	if n.AppIDVal != nil && *n.AppIDVal != "" {
		appID = *n.AppIDVal
	}
	xmlText := buildToastXML(n)
	if err := showToastWinRT(appID, xmlText); err != nil {
		return nil, Error{Kind: ErrorKindMsg, Msg: err.Error()}
	}
	return &NotificationHandle{
		notification: *n.Finalize(),
		events:       make(chan NotificationResponse, 1),
	}, nil
}

// WaitForAction mirrors NotificationHandle::wait_for_action.
func (h *NotificationHandle) WaitForAction(fn func(string)) {
	ev, ok := <-h.events
	if !ok {
		fn("__closed")
		return
	}
	if ev.Kind == NotificationResponseAction {
		fn(ev.Value)
		return
	}
	fn("__closed")
}

// WaitForResponse mirrors NotificationHandle::wait_for_response.
func (h *NotificationHandle) WaitForResponse(handler func(NotificationResponse)) error {
	ev, ok := <-h.events
	if !ok {
		return Error{Kind: ErrorKindMsg, Msg: "failed to get notification response: channel closed"}
	}
	handler(ev)
	return nil
}

// OnClose mirrors NotificationHandle::on_close.
func (h *NotificationHandle) OnClose(handler func(CloseReason)) {
	for ev := range h.events {
		if ev.Kind == NotificationResponseClosed {
			handler(ev.Reason)
			return
		}
	}
}

// Close releases handle resources.
func (h *NotificationHandle) Close() {}
