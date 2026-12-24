// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package winrtnotification

import (
	"crypto/sha1"
	"encoding/binary"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

// Interfaces of Windows, with the identifiers and the order of methods of the windows crate 0.62.2
// (src/Windows/Data/Xml/Dom, src/Windows/UI/Notifications), which tauri-winrt-notification 0.8.1 uses.
var (
	iidAgileObject                     = win32.MustParseGUID("{94ea2b94-e9cc-49e0-c0ff-ee64ca8f5b90}")
	iidActivationFactory               = win32.MustParseGUID("{00000035-0000-0000-c000-000000000046}")
	iidXmlDocument                     = win32.MustParseGUID("{f7f3a506-1e87-42d6-bcfb-b8c809fa5494}")
	iidXmlNode                         = win32.MustParseGUID("{1c741d59-2122-47d5-a856-83f3d4214875}")
	iidXmlNodeSerializer               = win32.MustParseGUID("{5cc5b382-e6dd-4991-abef-06d8d2e7bd0c}")
	iidToastNotificationFactory        = win32.MustParseGUID("{04124b20-82c6-4229-b109-fd9ed4662b53}")
	iidToastNotificationManagerStatics = win32.MustParseGUID("{50ac103f-d235-4598-bbef-98fe4d1a3ad4}")
	iidToastActivatedEventArgs         = win32.MustParseGUID("{e3bf92f3-c197-436f-8265-0625824f8dac}")

	iidActivatedHandler = typedEventHandlerIID("cinterface(IInspectable)")
	iidDismissedHandler = typedEventHandlerIID("rc(Windows.UI.Notifications.ToastDismissedEventArgs;{3f89d935-d9cb-4538-a0f0-ffe7659938f8})")
)

// Every WinRT interface starts with the methods of IUnknown and IInspectable.
const (
	slotRelease = 2
	inspectable = 6

	slotActivateInstance = inspectable + 0 // IActivationFactory

	slotCreateElement = inspectable + 3 // IXmlDocument: Doctype, Implementation, DocumentElement, CreateElement
	slotSetAttribute  = inspectable + 2 // IXmlElement: TagName, GetAttribute, SetAttribute
	// IXmlNode: NodeValue, SetNodeValue, NodeType, NodeName, ParentNode, ChildNodes, FirstChild, LastChild,
	// PreviousSibling, NextSibling, Attributes, HasChildNodes, OwnerDocument, InsertBefore, ReplaceChild,
	// RemoveChild, AppendChild
	slotAppendChild  = inspectable + 16
	slotGetXml       = inspectable + 0 // IXmlNodeSerializer: GetXml, InnerText, SetInnerText
	slotSetInnerText = inspectable + 2

	slotCreateToastNotification = inspectable + 0 // IToastNotificationFactory
	// IToastNotification: Content, SetExpirationTime, ExpirationTime, Dismissed, RemoveDismissed, Activated
	slotContent                   = inspectable + 0
	slotDismissed                 = inspectable + 3
	slotActivated                 = inspectable + 5
	slotCreateToastNotifierWithID = inspectable + 1 // IToastNotificationManagerStatics: CreateToastNotifier, …WithId
	slotShow                      = inspectable + 0 // IToastNotifier: Show, Hide
	slotHide                      = inspectable + 1
	slotArguments                 = inspectable + 0 // IToastActivatedEventArgs
	slotReason                    = inspectable + 0 // IToastDismissedEventArgs
)

// typedEventHandlerIID is GUID::from_signature of windows-core 0.62.2 for a TypedEventHandler whose
// sender is a ToastNotification: a generic interface of WinRT is named by the SHA-1 of its signature.
func typedEventHandlerIID(result string) win32.GUID {
	namespace := []byte{0x11, 0xf4, 0x7a, 0xd5, 0x7b, 0x73, 0x42, 0xc0, 0xab, 0xae, 0x87, 0x8b, 0x1e, 0x16, 0xad, 0xee}
	const sender = "rc(Windows.UI.Notifications.ToastNotification;{997e2675-059e-4e60-8b06-1760917c8b80})"
	sum := sha1.Sum(append(namespace, "pinterface({9de1c534-6ae1-11e0-84e1-18a905bcc53f};"+sender+";"+result+")"...))
	id := win32.GUID{
		Data1: binary.BigEndian.Uint32(sum[0:]),
		Data2: binary.BigEndian.Uint16(sum[4:]),
		Data3: binary.BigEndian.Uint16(sum[6:])&0x0fff | 5<<12,
	}
	copy(id.Data4[:], sum[8:16])
	id.Data4[0] = id.Data4[0]&0x3f | 0x80
	return id
}
