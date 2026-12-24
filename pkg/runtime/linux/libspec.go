package linux

import (
	"errors"
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/desktopapp"
)

// ErrLibraryMissing is returned when required GTK3 or WebKitGTK shared libraries
// cannot be loaded via dlopen at runtime.
var ErrLibraryMissing = errors.New("linux: required GTK3/WebKitGTK shared library not found")

// WebKitABI identifies a generation of the WebKitGTK ABI for GTK 3. The runtime uses 4.1.
type WebKitABI = desktopapp.WebKitABI

const (
	// WebKitABI41 represents libwebkit2gtk-4.1 (libsoup 3.0 + JavaScriptCore 4.1).
	WebKitABI41 = desktopapp.WebKitABI41
	// WebKitABI40 represents libwebkit2gtk-4.0 (libsoup 2.4 + JavaScriptCore 4.0).
	WebKitABI40 = desktopapp.WebKitABI40
)

// LibrarySpec describes a required or optional native shared library and its
// ordered soname fallback candidates.
type LibrarySpec struct {
	Name       string
	Candidates []string
	Optional   bool
}

// ResolvedLibraries holds the opaque dlopen handles and resolved sonames for
// the Linux GTK3 + WebKitGTK stack.
type ResolvedLibraries struct {
	GLib          uintptr
	GLibName      string
	GObject       uintptr
	GObjectName   string
	GIO           uintptr
	GIOName       string
	GDK           uintptr
	GDKName       string
	GdkPixbuf     uintptr
	GdkPixbufName string
	GTK           uintptr
	GTKName       string
	WebKit        uintptr
	WebKitName    string
	WebKitABI     WebKitABI
	JSC           uintptr
	JSCName       string
	Soup          uintptr
	SoupName      string
}

// CoreLibrarySpecs returns the ordered GTK3/GLib/GObject/GIO/GDK libraries
// required before loading WebKit2GTK.
func CoreLibrarySpecs() []LibrarySpec {
	return []LibrarySpec{
		{
			Name:       "glib",
			Candidates: []string{"libglib-2.0.so.0", "libglib-2.0.so"},
		},
		{
			Name:       "gobject",
			Candidates: []string{"libgobject-2.0.so.0", "libgobject-2.0.so"},
		},
		{
			Name:       "gio",
			Candidates: []string{"libgio-2.0.so.0", "libgio-2.0.so"},
		},
		{
			Name:       "gdk",
			Candidates: []string{"libgdk-3.so.0", "libgdk-3.so"},
		},
		{
			Name:       "gdk_pixbuf",
			Candidates: []string{"libgdk_pixbuf-2.0.so.0", "libgdk_pixbuf-2.0.so"},
			Optional:   true,
		},
		{
			Name:       "gtk",
			Candidates: []string{"libgtk-3.so.0", "libgtk-3.so"},
		},
	}
}

// WebKitCandidateGroup pairs a WebKit2GTK ABI version with its matching
// JavaScriptCore and libsoup sonames so libsoup-2.4 and libsoup-3.0 are never
// mixed in the same process.
type WebKitCandidateGroup struct {
	ABI              WebKitABI
	WebKitCandidates []string
	JSCCandidates    []string
	SoupCandidates   []string
}

// WebKitCandidateGroups returns the WebKitGTK ABI groups in the order in which LoadLibraries tries them. An application
// needs the first one.
func WebKitCandidateGroups() []WebKitCandidateGroup {
	return []WebKitCandidateGroup{
		{
			ABI:              WebKitABI41,
			WebKitCandidates: []string{"libwebkit2gtk-4.1.so.0", "libwebkit2gtk-4.1.so"},
			JSCCandidates:    []string{"libjavascriptcoregtk-4.1.so.0", "libjavascriptcoregtk-4.1.so"},
			SoupCandidates:   []string{"libsoup-3.0.so.0", "libsoup-3.0.so"},
		},
		{
			ABI:              WebKitABI40,
			WebKitCandidates: []string{"libwebkit2gtk-4.0.so.0", "libwebkit2gtk-4.0.so"},
			JSCCandidates:    []string{"libjavascriptcoregtk-4.0.so.0", "libjavascriptcoregtk-4.0.so"},
			SoupCandidates:   []string{"libsoup-2.4.so.0", "libsoup-2.4.so"},
		},
	}
}

type dlopenFunc func(name string) (uintptr, error)

func openFirstCandidate(openFn dlopenFunc, candidates []string) (uintptr, string, error) {
	var errs []string
	for _, cand := range candidates {
		h, err := openFn(cand)
		if err == nil && h != 0 {
			return h, cand, nil
		}
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", cand, err))
		} else {
			errs = append(errs, fmt.Sprintf("%s: returned null handle", cand))
		}
	}
	return 0, "", errors.New(strings.Join(errs, "; "))
}

// resolveLibraries loads the GTK3 core stack and WebKit2GTK (4.1 with 4.0
// fallback) using openFn. It is pure Go so library resolution order and error
// formatting are unit-testable on any host OS.
func resolveLibraries(openFn dlopenFunc) (*ResolvedLibraries, error) {
	if openFn == nil {
		return nil, fmt.Errorf("%w: dlopen function is nil", ErrLibraryMissing)
	}

	res := &ResolvedLibraries{}
	for _, spec := range CoreLibrarySpecs() {
		h, name, err := openFirstCandidate(openFn, spec.Candidates)
		if err != nil {
			if spec.Optional {
				continue
			}
			return nil, formatMissingLibraryError(spec.Name, spec.Candidates, err)
		}
		switch spec.Name {
		case "glib":
			res.GLib, res.GLibName = h, name
		case "gobject":
			res.GObject, res.GObjectName = h, name
		case "gio":
			res.GIO, res.GIOName = h, name
		case "gdk":
			res.GDK, res.GDKName = h, name
		case "gdk_pixbuf":
			res.GdkPixbuf, res.GdkPixbufName = h, name
		case "gtk":
			res.GTK, res.GTKName = h, name
		}
	}

	var webkitErrs []string
	var matchedGroup *WebKitCandidateGroup
	for i := range WebKitCandidateGroups() {
		grp := WebKitCandidateGroups()[i]
		h, name, err := openFirstCandidate(openFn, grp.WebKitCandidates)
		if err == nil && h != 0 {
			res.WebKit = h
			res.WebKitName = name
			res.WebKitABI = grp.ABI
			matchedGroup = &grp
			break
		}
		webkitErrs = append(webkitErrs, fmt.Sprintf("WebKit2GTK %s (%v)", grp.ABI, err))
	}
	if matchedGroup == nil {
		var allCandidates []string
		for _, grp := range WebKitCandidateGroups() {
			allCandidates = append(allCandidates, grp.WebKitCandidates...)
		}
		return nil, formatMissingLibraryError("webkit2gtk", allCandidates, errors.New(strings.Join(webkitErrs, "; ")))
	}

	jscHandle, jscName, err := openFirstCandidate(openFn, matchedGroup.JSCCandidates)
	if err != nil {
		return nil, formatMissingLibraryError("javascriptcoregtk-"+string(matchedGroup.ABI), matchedGroup.JSCCandidates, err)
	}
	res.JSC = jscHandle
	res.JSCName = jscName

	// libsoup is optional for symbol resolution if WebKit already exposes it via RTLD_GLOBAL,
	// but opening the ABI-matched libsoup ensures soup_message_headers_* symbols resolve cleanly.
	if soupHandle, soupName, soupErr := openFirstCandidate(openFn, matchedGroup.SoupCandidates); soupErr == nil && soupHandle != 0 {
		res.Soup = soupHandle
		res.SoupName = soupName
	}

	return res, nil
}

func formatMissingLibraryError(component string, tried []string, cause error) error {
	return fmt.Errorf(
		"%w: could not load %s (tried: %s): %v. Install the GTK3 and WebKitGTK runtime packages:\n"+
			"  Debian/Ubuntu: sudo apt-get install libgtk-3-0 libwebkit2gtk-4.1-0\n"+
			"  Fedora/RHEL:   sudo dnf install gtk3 webkit2gtk4.1\n"+
			"  Arch Linux:    sudo pacman -S gtk3 webkit2gtk-4.1",
		ErrLibraryMissing,
		component,
		strings.Join(tried, ", "),
		cause,
	)
}
