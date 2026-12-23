// Generated from rustc 1.98.1 std::path::Path oracle (131 spellings).
package ios

import "testing"

func TestRustPathSemanticsOracle(t *testing.T) {
	cases := []struct {
		in           string
		fileName     string
		hasFileName  bool
		stem         string
		hasStem      bool
		ext          string
		hasExt       bool
		withExt      string
		withExtEmpty string
	}{
		{"", "", false, "", false, "", false, "", ""},
		{".", "", false, "", false, "", false, ".", "."},
		{"..", "", false, "", false, "", false, "..", ".."},
		{"/", "", false, "", false, "", false, "/", "/"},
		{"//", "", false, "", false, "", false, "//", "//"},
		{"///", "", false, "", false, "", false, "///", "///"},
		{"/.", "", false, "", false, "", false, "/.", "/."},
		{"/..", "", false, "", false, "", false, "/..", "/.."},
		{"./", "", false, "", false, "", false, "./", "./"},
		{"../", "", false, "", false, "", false, "../", "../"},
		{"./.", "", false, "", false, "", false, "./.", "./."},
		{"../..", "", false, "", false, "", false, "../..", "../.."},
		{"a", "a", true, "a", true, "", false, "a.framework", "a"},
		{"a/", "a", true, "a", true, "", false, "a.framework", "a"},
		{"a//", "a", true, "a", true, "", false, "a.framework", "a"},
		{"a/.", "a", true, "a", true, "", false, "a.framework", "a"},
		{"a/..", "", false, "", false, "", false, "a/..", "a/.."},
		{"./a", "a", true, "a", true, "", false, "./a.framework", "./a"},
		{"./a/", "a", true, "a", true, "", false, "./a.framework", "./a"},
		{"./a/.", "a", true, "a", true, "", false, "./a.framework", "./a"},
		{"a/b", "b", true, "b", true, "", false, "a/b.framework", "a/b"},
		{"a/b/", "b", true, "b", true, "", false, "a/b.framework", "a/b"},
		{"a/b/.", "b", true, "b", true, "", false, "a/b.framework", "a/b"},
		{".hidden", ".hidden", true, ".hidden", true, "", false, ".hidden.framework", ".hidden"},
		{".hidden/", ".hidden", true, ".hidden", true, "", false, ".hidden.framework", ".hidden"},
		{".hidden/.", ".hidden", true, ".hidden", true, "", false, ".hidden.framework", ".hidden"},
		{".hidden.framework", ".hidden.framework", true, ".hidden", true, "framework", true, ".hidden.framework", ".hidden"},
		{".hidden.framework/", ".hidden.framework", true, ".hidden", true, "framework", true, ".hidden.framework", ".hidden"},
		{".hidden.framework/.", ".hidden.framework", true, ".hidden", true, "framework", true, ".hidden.framework", ".hidden"},
		{"foo.", "foo.", true, "foo", true, "", true, "foo.framework", "foo"},
		{"foo./", "foo.", true, "foo", true, "", true, "foo.framework", "foo"},
		{"foo./.", "foo.", true, "foo", true, "", true, "foo.framework", "foo"},
		{"foo..", "foo..", true, "foo.", true, "", true, "foo..framework", "foo."},
		{"foo../", "foo..", true, "foo.", true, "", true, "foo..framework", "foo."},
		{"foo../.", "foo..", true, "foo.", true, "", true, "foo..framework", "foo."},
		{"foo..framework", "foo..framework", true, "foo.", true, "framework", true, "foo..framework", "foo."},
		{"foo.bar.", "foo.bar.", true, "foo.bar", true, "", true, "foo.bar.framework", "foo.bar"},
		{"foo.bar.baz", "foo.bar.baz", true, "foo.bar", true, "baz", true, "foo.bar.framework", "foo.bar"},
		{"Thing.framework", "Thing.framework", true, "Thing", true, "framework", true, "Thing.framework", "Thing"},
		{"Thing.framework/", "Thing.framework", true, "Thing", true, "framework", true, "Thing.framework", "Thing"},
		{"Thing.framework//", "Thing.framework", true, "Thing", true, "framework", true, "Thing.framework", "Thing"},
		{"Thing.framework/.", "Thing.framework", true, "Thing", true, "framework", true, "Thing.framework", "Thing"},
		{"Thing.framework/./.", "Thing.framework", true, "Thing", true, "framework", true, "Thing.framework", "Thing"},
		{"vendor/Kit.framework", "Kit.framework", true, "Kit", true, "framework", true, "vendor/Kit.framework", "vendor/Kit"},
		{"vendor/Kit.framework/", "Kit.framework", true, "Kit", true, "framework", true, "vendor/Kit.framework", "vendor/Kit"},
		{"vendor/Kit.framework/.", "Kit.framework", true, "Kit", true, "framework", true, "vendor/Kit.framework", "vendor/Kit"},
		{"vendor/Kit.framework/./", "Kit.framework", true, "Kit", true, "framework", true, "vendor/Kit.framework", "vendor/Kit"},
		{"vendor/Kit.framework/..", "", false, "", false, "", false, "vendor/Kit.framework/..", "vendor/Kit.framework/.."},
		{"vendor/Kit", "Kit", true, "Kit", true, "", false, "vendor/Kit.framework", "vendor/Kit"},
		{"vendor/Kit/", "Kit", true, "Kit", true, "", false, "vendor/Kit.framework", "vendor/Kit"},
		{"vendor/Kit/.", "Kit", true, "Kit", true, "", false, "vendor/Kit.framework", "vendor/Kit"},
		{"vendor/Kit.", "Kit.", true, "Kit", true, "", true, "vendor/Kit.framework", "vendor/Kit"},
		{"vendor/Kit./.", "Kit.", true, "Kit", true, "", true, "vendor/Kit.framework", "vendor/Kit"},
		{"vendor/.hidden", ".hidden", true, ".hidden", true, "", false, "vendor/.hidden.framework", "vendor/.hidden"},
		{"vendor/.hidden/", ".hidden", true, ".hidden", true, "", false, "vendor/.hidden.framework", "vendor/.hidden"},
		{"vendor/.hidden/.", ".hidden", true, ".hidden", true, "", false, "vendor/.hidden.framework", "vendor/.hidden"},
		{"vendor/.hidden.framework", ".hidden.framework", true, ".hidden", true, "framework", true, "vendor/.hidden.framework", "vendor/.hidden"},
		{"vendor/.hidden.framework/.", ".hidden.framework", true, ".hidden", true, "framework", true, "vendor/.hidden.framework", "vendor/.hidden"},
		{"vendor/Demo.xcframework", "Demo.xcframework", true, "Demo", true, "xcframework", true, "vendor/Demo.framework", "vendor/Demo"},
		{"vendor/Demo.xcframework/", "Demo.xcframework", true, "Demo", true, "xcframework", true, "vendor/Demo.framework", "vendor/Demo"},
		{"vendor/Demo.xcframework/.", "Demo.xcframework", true, "Demo", true, "xcframework", true, "vendor/Demo.framework", "vendor/Demo"},
		{"vendor/Demo.xcframework/..", "", false, "", false, "", false, "vendor/Demo.xcframework/..", "vendor/Demo.xcframework/.."},
		{"vendor/a/b/c.framework/.", "c.framework", true, "c", true, "framework", true, "vendor/a/b/c.framework", "vendor/a/b/c"},
		{"vendor/a/b/c.d.framework/", "c.d.framework", true, "c.d", true, "framework", true, "vendor/a/b/c.d.framework", "vendor/a/b/c.d"},
		{"a/b/.git", ".git", true, ".git", true, "", false, "a/b/.git.framework", "a/b/.git"},
		{"a/b/.git/", ".git", true, ".git", true, "", false, "a/b/.git.framework", "a/b/.git"},
		{"a/b/.git/.", ".git", true, ".git", true, "", false, "a/b/.git.framework", "a/b/.git"},
		{"a/b/.a.b", ".a.b", true, ".a", true, "b", true, "a/b/.a.framework", "a/b/.a"},
		{"a/b/.a.b/", ".a.b", true, ".a", true, "b", true, "a/b/.a.framework", "a/b/.a"},
		{"a/b/.a.b/.", ".a.b", true, ".a", true, "b", true, "a/b/.a.framework", "a/b/.a"},
		{"a/b/..a", "..a", true, ".", true, "a", true, "a/b/..", "a/b/.."},
		{"a/b/..a/", "..a", true, ".", true, "a", true, "a/b/..framework", "a/b/."},
		{"a/b/..a/.", "..a", true, ".", true, "a", true, "a/b/..framework", "a/b/."},
		{"a/b/..framework", "..framework", true, ".", true, "framework", true, "a/b/..", "a/b/.."},
		{"a/b/...framework", "...framework", true, "..", true, "framework", true, "a/b/...framework", "a/b/.."},
		{"...", "...", true, "..", true, "", true, "...framework", ".."},
		{"....", "....", true, "...", true, "", true, "....framework", "..."},
		{".../", "...", true, "..", true, "", true, "...framework", ".."},
		{".../.", "...", true, "..", true, "", true, "...framework", ".."},
		{"..a", "..a", true, ".", true, "a", true, "..", ".."},
		{"..a.", "..a.", true, "..a", true, "", true, "..a.framework", "..a"},
		{".a.", ".a.", true, ".a", true, "", true, ".a.framework", ".a"},
		{".a..", ".a..", true, ".a.", true, "", true, ".a..framework", ".a."},
		{"a..b", "a..b", true, "a.", true, "b", true, "a..framework", "a."},
		{"a.b/c", "c", true, "c", true, "", false, "a.b/c.framework", "a.b/c"},
		{"a.framework/b", "b", true, "b", true, "", false, "a.framework/b.framework", "a.framework/b"},
		{"a.framework/b.dylib", "b.dylib", true, "b", true, "dylib", true, "a.framework/b.framework", "a.framework/b"},
		{"a.framework/b.framework", "b.framework", true, "b", true, "framework", true, "a.framework/b.framework", "a.framework/b"},
		{"a.framework/b.framework/.", "b.framework", true, "b", true, "framework", true, "a.framework/b.framework", "a.framework/b"},
		{"/Absolute/Kit.framework", "Kit.framework", true, "Kit", true, "framework", true, "/Absolute/Kit.framework", "/Absolute/Kit"},
		{"/Absolute/Kit.framework/", "Kit.framework", true, "Kit", true, "framework", true, "/Absolute/Kit.framework", "/Absolute/Kit"},
		{"/Absolute/Kit.framework/.", "Kit.framework", true, "Kit", true, "framework", true, "/Absolute/Kit.framework", "/Absolute/Kit"},
		{"/Absolute/Kit", "Kit", true, "Kit", true, "", false, "/Absolute/Kit.framework", "/Absolute/Kit"},
		{"/Absolute/.hidden", ".hidden", true, ".hidden", true, "", false, "/Absolute/.hidden.framework", "/Absolute/.hidden"},
		{"/Absolute/foo.", "foo.", true, "foo", true, "", true, "/Absolute/foo.framework", "/Absolute/foo"},
		{"/Absolute/Kit.xcframework/.", "Kit.xcframework", true, "Kit", true, "xcframework", true, "/Absolute/Kit.framework", "/Absolute/Kit"},
		{"AudioToolbox", "AudioToolbox", true, "AudioToolbox", true, "", false, "AudioToolbox.framework", "AudioToolbox"},
		{"CoreBluetooth.framework", "CoreBluetooth.framework", true, "CoreBluetooth", true, "framework", true, "CoreBluetooth.framework", "CoreBluetooth"},
		{"CoreBluetooth.FRAMEWORK", "CoreBluetooth.FRAMEWORK", true, "CoreBluetooth", true, "FRAMEWORK", true, "CoreBluetooth.framework", "CoreBluetooth"},
		{"CoreBluetooth.Framework", "CoreBluetooth.Framework", true, "CoreBluetooth", true, "Framework", true, "CoreBluetooth.framework", "CoreBluetooth"},
		{"My App.framework", "My App.framework", true, "My App", true, "framework", true, "My App.framework", "My App"},
		{"My App.framework/", "My App.framework", true, "My App", true, "framework", true, "My App.framework", "My App"},
		{"My App.framework/.", "My App.framework", true, "My App", true, "framework", true, "My App.framework", "My App"},
		{"My App", "My App", true, "My App", true, "", false, "My App.framework", "My App"},
		{"My App.", "My App.", true, "My App", true, "", true, "My App.framework", "My App"},
		{"dir with spaces/Kit.framework/.", "Kit.framework", true, "Kit", true, "framework", true, "dir with spaces/Kit.framework", "dir with spaces/Kit"},
		{"dir/한글.framework/.", "한글.framework", true, "한글", true, "framework", true, "dir/한글.framework", "dir/한글"},
		{"한글", "한글", true, "한글", true, "", false, "한글.framework", "한글"},
		{"한글.framework/", "한글.framework", true, "한글", true, "framework", true, "한글.framework", "한글"},
		{"한글.", "한글.", true, "한글", true, "", true, "한글.framework", "한글"},
		{"a/./b/./Kit.framework/.", "Kit.framework", true, "Kit", true, "framework", true, "a/./b/./Kit.framework", "a/./b/./Kit"},
		{"a/../b/Kit.framework/.", "Kit.framework", true, "Kit", true, "framework", true, "a/../b/Kit.framework", "a/../b/Kit"},
		{"a/b/c/././.", "c", true, "c", true, "", false, "a/b/c.framework", "a/b/c"},
		{"libfoo.a", "libfoo.a", true, "libfoo", true, "a", true, "libfoo.framework", "libfoo"},
		{"libfoo.dylib", "libfoo.dylib", true, "libfoo", true, "dylib", true, "libfoo.framework", "libfoo"},
		{"libfoo.so", "libfoo.so", true, "libfoo", true, "so", true, "libfoo.framework", "libfoo"},
		{"libfoo.tbd", "libfoo.tbd", true, "libfoo", true, "tbd", true, "libfoo.framework", "libfoo"},
		{"foo.framework.zip", "foo.framework.zip", true, "foo.framework", true, "zip", true, "foo.framework.framework", "foo.framework"},
		{"foo.bar/baz", "baz", true, "baz", true, "", false, "foo.bar/baz.framework", "foo.bar/baz"},
		{"foo.bar/", "foo.bar", true, "foo", true, "bar", true, "foo.framework", "foo"},
		{"foo.bar/.", "foo.bar", true, "foo", true, "bar", true, "foo.framework", "foo"},
		{"foo.bar/..", "", false, "", false, "", false, "foo.bar/..", "foo.bar/.."},
		{"a//b//Kit.framework//.", "Kit.framework", true, "Kit", true, "framework", true, "a//b//Kit.framework", "a//b//Kit"},
		{"a/b/.", "b", true, "b", true, "", false, "a/b.framework", "a/b"},
		{"a/b/..", "", false, "", false, "", false, "a/b/..", "a/b/.."},
		{"a/./", "a", true, "a", true, "", false, "a.framework", "a"},
		{"///Kit.framework///.", "Kit.framework", true, "Kit", true, "framework", true, "///Kit.framework", "///Kit"},
		{"x.y.z.framework/.", "x.y.z.framework", true, "x.y.z", true, "framework", true, "x.y.z.framework", "x.y.z"},
		{".x.y.framework/.", ".x.y.framework", true, ".x.y", true, "framework", true, ".x.y.framework", ".x.y"},
		{"x..framework/.", "x..framework", true, "x.", true, "framework", true, "x..framework", "x."},
		{"..framework/.", "..framework", true, ".", true, "framework", true, "..framework", "."},
	}
	for _, tc := range cases {
		fn, hasFN := rustPathFileName(tc.in)
		if fn != tc.fileName || hasFN != tc.hasFileName {
			t.Errorf("file_name(%q) = (%q, %v), want (%q, %v)", tc.in, fn, hasFN, tc.fileName, tc.hasFileName)
		}
		stem, hasStem, ext, hasExt := rustPathSplitStemExt(tc.in)
		if stem != tc.stem || hasStem != tc.hasStem || ext != tc.ext || hasExt != tc.hasExt {
			t.Errorf("split(%q) = (stem=%q/%v ext=%q/%v), want (stem=%q/%v ext=%q/%v)", tc.in, stem, hasStem, ext, hasExt, tc.stem, tc.hasStem, tc.ext, tc.hasExt)
		}
		if got := rustPathWithExtension(tc.in, "framework"); got != tc.withExt {
			t.Errorf("with_extension(%q, framework) = %q, want %q", tc.in, got, tc.withExt)
		}
		if got := rustPathWithExtension(tc.in, ""); got != tc.withExtEmpty {
			t.Errorf("with_extension(%q, empty) = %q, want %q", tc.in, got, tc.withExtEmpty)
		}
	}
}
