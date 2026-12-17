package main

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestWindowsAppManifestIsValidXMLAndDeclaresModernCapabilities(t *testing.T) {
	t.Parallel()

	var doc any
	if err := xml.Unmarshal([]byte(winAppManifest), &doc); err != nil {
		t.Fatalf("winAppManifest is not valid XML: %v", err)
	}

	requiredSnippets := []string{
		"{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}", // Windows 8
		"{1f676c76-80e1-4239-95bb-83d0f6d0da78}", // Windows 8.1
		"{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}", // Windows 10 / 11
		"PerMonitorV2",
		`longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>`,
		`activeCodePage xmlns="http://schemas.microsoft.com/SMI/2019/WindowsSettings">UTF-8</activeCodePage>`,
		"Microsoft.Windows.Common-Controls",
	}
	for _, want := range requiredSnippets {
		if !strings.Contains(winAppManifest, want) {
			t.Errorf("winAppManifest missing %q", want)
		}
	}
}
