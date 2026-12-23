package infer

import "testing"

func TestOLE2ClassifierHook(t *testing.T) {
	ole2Header := []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	orig := OLE2Classifier
	defer func() { OLE2Classifier = orig }()

	// Without OLE2Classifier, OLE2 buffers visibly report application/x-ole-storage (msi).
	OLE2Classifier = nil
	if got, ok := Get(ole2Header); !ok || got.MimeType != "application/x-ole-storage" {
		t.Fatalf("nil OLE2Classifier: got %+v ok=%v, want application/x-ole-storage", got, ok)
	}

	// With OLE2Classifier wired, doc/xls/ppt are classified distinctly.
	for _, tc := range []struct {
		kind string
		mime string
	}{
		{"doc", "application/msword"},
		{"xls", "application/vnd.ms-excel"},
		{"ppt", "application/vnd.ms-powerpoint"},
	} {
		OLE2Classifier = func([]byte) string { return tc.kind }
		if got, ok := Get(ole2Header); !ok || got.MimeType != tc.mime {
			t.Fatalf("OLE2Classifier=%q: got %+v ok=%v, want %q", tc.kind, got, ok, tc.mime)
		}
	}
}
