// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Placeholder documenting cargo-mobile2 0.22.5, src/os/windows/ln.rs.
// Upstream uses Win32 CreateFileW(FILE_FLAG_OPEN_REPARSE_POINT | FILE_FLAG_DELETE_ON_CLOSE)
// and std::os::windows::fs::symlink_{dir,file} with ERROR_PRIVILEGE_NOT_HELD mapped to
// util.ErrSymlinkNotAllowed. Pure Go symlink call construction lives in util/ln.go.

package osutil
