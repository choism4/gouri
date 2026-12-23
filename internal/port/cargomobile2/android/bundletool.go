// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/bundletool.rs.
//
// Explicitly retired:
//   - install (downloads bundletool JAR from GitHub via ureq or runs Homebrew on macOS;
//     no network downloads or package installers run in this slice)

package android

import (
	"fmt"
	"runtime"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// BundletoolJarVersion is the pinned bundletool release in cargo-mobile2 0.22.5.
const BundletoolJarVersion = "1.8.0"

// BundletoolJarInfo mirrors cargo_mobile2::android::bundletool::BundletoolJarInfo.
type BundletoolJarInfo struct {
	Version string
}

// DefaultBundletoolJarInfo mirrors cargo_mobile2::android::bundletool::BUNDLE_TOOL_JAR_INFO.
var DefaultBundletoolJarInfo = BundletoolJarInfo{Version: BundletoolJarVersion}

// FileName mirrors BundletoolJarInfo::file_name.
func (b BundletoolJarInfo) FileName() string {
	return fmt.Sprintf("bundletool-all-%s.jar", b.Version)
}

// InstallationPathForOS mirrors BundletoolJarInfo::installation_path for an explicit tools dir and GOOS.
func (b BundletoolJarInfo) InstallationPathForOS(toolsDir, goos string) string {
	return util.PrefixPathForOS(toolsDir, b.FileName(), goos)
}

// DownloadURL mirrors BundletoolJarInfo::download_url.
func (b BundletoolJarInfo) DownloadURL() string {
	return fmt.Sprintf("https://github.com/google/bundletool/releases/download/%s/%s", b.Version, b.FileName())
}

// RunCommandForOS mirrors BundletoolJarInfo::run_command (inherited env, duplicated streams).
func (b BundletoolJarInfo) RunCommandForOS(toolsDir, goos string) util.Command {
	return util.Cmd(util.AddEnv(nil), "java", "-jar", b.InstallationPathForOS(toolsDir, goos)).DupStdio()
}

// BundletoolCommandForOS mirrors cargo_mobile2::android::bundletool::command.
// On macOS it invokes `bundletool` directly; on other OSes it invokes `java -jar <jar>`.
func BundletoolCommandForOS(toolsDir, goos string) util.Command {
	if goos == "darwin" {
		return util.Cmd(util.AddEnv(nil), "bundletool").DupStdio()
	}
	return DefaultBundletoolJarInfo.RunCommandForOS(toolsDir, goos)
}

// BundletoolCommand mirrors cargo_mobile2::android::bundletool::command for runtime.GOOS.
func BundletoolCommand() (util.Command, error) {
	if runtime.GOOS == "darwin" {
		return BundletoolCommandForOS("", runtime.GOOS), nil
	}
	toolsDir, err := util.ToolsDir()
	if err != nil {
		return util.Command{}, err
	}
	return BundletoolCommandForOS(toolsDir, runtime.GOOS), nil
}
