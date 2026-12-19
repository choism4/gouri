package notification

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"strings"
	"unicode/utf16"
)

const defaultWindowsAppUserModelID = `{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe`

// BuildWindowsToastXML builds an XML-escaped ToastGeneric payload from opts.
func BuildWindowsToastXML(opts NotificationOptions) string {
	var b strings.Builder
	b.WriteString(`<toast><visual><binding template="ToastGeneric"><text>`)
	writeEscapedXMLText(&b, opts.Title)
	b.WriteString(`</text>`)
	if sub := strings.TrimSpace(opts.Subtitle); sub != "" {
		b.WriteString(`<text>`)
		writeEscapedXMLText(&b, sub)
		b.WriteString(`</text>`)
	}
	if body := strings.TrimSpace(opts.Body); body != "" {
		b.WriteString(`<text>`)
		writeEscapedXMLText(&b, body)
		b.WriteString(`</text>`)
	}
	b.WriteString(`</binding></visual></toast>`)
	return b.String()
}

// ResolveWindowsAppUserModelID returns the normalized Windows AppUserModelID
// from identifier when set, falling back to PowerShell's AUMID only when empty.
func ResolveWindowsAppUserModelID(identifier string) string {
	cleaned := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, identifier))
	if cleaned == "" {
		return defaultWindowsAppUserModelID
	}
	return cleaned
}

func escapePowerShellSingleQuoted(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// BuildWindowsToastScript returns a self-contained PowerShell WinRT script
// that displays opts as a native Windows Toast notification using strict Base64
// XML transport (preventing PowerShell interpolation/injection). It falls back
// to the default PowerShell AppUserModelID; use BuildWindowsToastScriptWithAppID
// to attribute notifications to the app's configured Identifier.
func BuildWindowsToastScript(opts NotificationOptions) string {
	return BuildWindowsToastScriptWithAppID(opts, "")
}

// BuildWindowsToastScriptWithAppID returns a self-contained PowerShell WinRT
// script displaying opts as a Windows Toast notification attributed to
// appUserModelID when non-empty (falling back to the default PowerShell AUMID
// only when empty).
func BuildWindowsToastScriptWithAppID(opts NotificationOptions, appUserModelID string) string {
	toastXML := BuildWindowsToastXML(opts)
	xmlB64 := base64.StdEncoding.EncodeToString([]byte(toastXML))
	aumid := escapePowerShellSingleQuoted(ResolveWindowsAppUserModelID(appUserModelID))
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$xmlText = [System.Text.Encoding]::UTF8.GetString([System.Convert]::FromBase64String('%s'))
$doc = New-Object Windows.Data.Xml.Dom.XmlDocument
$doc.LoadXml($xmlText)
$toast = New-Object Windows.UI.Notifications.ToastNotification $doc
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('%s').Show($toast)
`, xmlB64, aumid)
}

// EncodePowerShellUTF16LE encodes script as Base64 UTF-16LE for `-EncodedCommand`.
func EncodePowerShellUTF16LE(script string) string {
	units := utf16.Encode([]rune(script))
	var buf bytes.Buffer
	buf.Grow(len(units) * 2)
	for _, u := range units {
		var le [2]byte
		binary.LittleEndian.PutUint16(le[:], u)
		buf.Write(le[:])
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func writeEscapedXMLText(b *strings.Builder, s string) {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\x00' {
			return -1
		}
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return -1
		}
		return r
	}, s)
	_ = xml.EscapeText(b, []byte(cleaned))
}
