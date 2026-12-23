// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/windows/info.rs.
// Win32 VerifyVersionInfoW calls are omitted for Zero-Cgo headless portability;
// the version table and formatting match upstream verbatim.

package osutil

import "fmt"

// WindowsVersionEntry mirrors a tuple in src/os/windows/info.rs::VERSION_LIST.
type WindowsVersionEntry struct {
	Name        string
	Major       uint32
	Minor       uint32
	ServicePack uint16
	ProductType uint8
	BuildNumber *uint32
}

func u32Ptr(v uint32) *uint32 { return &v }

// WindowsVersionList mirrors src/os/windows/info.rs::VERSION_LIST.
var WindowsVersionList = []WindowsVersionEntry{
	{"Windows 11", 10, 0, 0, 1, u32Ptr(22000)},
	{"Windows 10", 10, 0, 0, 1, nil},
	{"Windows Server 2019", 10, 0, 0, 3, u32Ptr(17623)},
	{"Windows Server 2016", 10, 0, 0, 3, nil},
	{"Windows 8.1", 6, 3, 0, 1, nil},
	{"Windows Server 2012 R2", 6, 3, 0, 3, nil},
	{"Windows 8", 6, 2, 0, 1, nil},
	{"Windows Server 2012", 6, 2, 0, 3, nil},
	{"Windows 7 Service Pack 1", 6, 1, 1, 1, nil},
	{"Windows 7", 6, 1, 0, 1, nil},
	{"Windows Server 2008 R2 Service Pack 1", 6, 1, 1, 3, nil},
	{"Windows Server 2008 R2", 6, 1, 0, 3, nil},
	{"Windows Server 2008", 6, 0, 0, 3, nil},
	{"Windows Vista Service Pack 2", 6, 0, 2, 1, nil},
	{"Windows Vista Service Pack 1", 6, 0, 1, 1, nil},
	{"Windows Vista", 6, 0, 0, 1, nil},
	{"Windows Server 2003 Service Pack 2", 5, 2, 2, 3, nil},
	{"Windows Server 2003 Service Pack 1", 5, 2, 1, 3, nil},
	{"Windows Server 2003", 5, 2, 0, 3, nil},
	{"Windows XP 64-Bit Edition", 5, 2, 0, 1, nil},
	{"Windows XP Service Pack 3", 5, 1, 3, 1, nil},
	{"Windows XP Service Pack 2", 5, 1, 2, 1, nil},
	{"Windows XP Service Pack 1", 5, 1, 1, 1, nil},
	{"Windows XP", 5, 1, 0, 1, nil},
	{"Windows 2000", 5, 0, 0, 1, nil},
}

// MatchWindowsVersion evaluates WindowsVersionList using a caller-supplied
// VerifyVersionInfoW predicate so tests run on any OS.
func MatchWindowsVersion(verify func(entry WindowsVersionEntry) bool) (Info, error) {
	for _, entry := range WindowsVersionList {
		if verify(entry) {
			return Info{
				Name:    entry.Name,
				Version: fmt.Sprintf("%d.%d", entry.Major, entry.Minor),
			}, nil
		}
	}
	return Info{}, fmt.Errorf("Failed to find Version")
}
