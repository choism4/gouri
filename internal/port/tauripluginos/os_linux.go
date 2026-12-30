//go:build !android

// SPDX-License-Identifier: MIT
//
// Translated from os_info 3.15.0, src/linux, sys-locale 0.3.2, src/unix.rs, and gethostname 1.1.0, src/lib.rs.

package tauripluginos

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

func version() string {
	// The status of the program is of no interest, as in Rust.
	if program, err := exec.LookPath("lsb_release"); err == nil {
		var out strings.Builder
		cmd := exec.Command(program, "-a")
		cmd.Stdout = &out
		if cmd.Start() == nil {
			_ = cmd.Wait()
			if v, ok := lsbVersion(out.String()); ok {
				return v
			}
		}
	}
	return releaseVersion("/")
}

// distributors are the words after "Distributor ID:" for which os_info has a type. With another one it reads the files.
var distributors = strings.Fields(`Alpaquita Amazon AmazonAMI AOSC Arch Artix Bluefin cachyos CentOS Debian Elementary
	EndeavourOS Fedora Garuda Gentoo Kali Linuxmint MaboxLinux ManjaroLinux Manjaro-ARM Mariner NixOS NobaraLinux Uos
	OpenCloudOS openEuler openSUSE OracleServer Pika Pop Raspbian RedHatEnterprise RedHatEnterpriseServer Solus SUSE Ubuntu
	UltramarineLinux VoidLinux Zorin`)

func lsbVersion(out string) (string, bool) {
	if id, ok := findPrefixedWord(out, "Distributor ID:"); !ok || !slices.Contains(distributors, id) {
		return "", false
	}
	v, ok := findPrefixedVersion(out, "Release:")
	if !ok {
		return "Unknown", true
	}
	if v == "rolling" {
		return "Rolling Release", true
	}
	return versionText(v), true
}

// known are the values of ID in os-release for which os_info has a type. With another one it goes on to the next file.
var known = strings.Fields(`almalinux alpaquita alpine altlinux amzn aosc arch archarm artix bazzite bluefin cachyos centos
	debian elementary fedora instantos kali neon manjaro-arm linuxmint mariner nixos nobara Uos opencloudos openEuler ol opensuse
	opensuse-leap opensuse-microos opensuse-tumbleweed pika rhel rocky sled sles sles_sap ubuntu ultramarine void zorin`)

func releaseVersion(root string) string {
	for _, f := range []struct{ path, prefix string }{{"etc/os-release", ""}, {"etc/mariner-release", "CBL-Mariner"},
		{"etc/centos-release", "release"}, {"etc/fedora-release", "release"}, {"etc/alpine-release", ""}, {"etc/redhat-release", "release"}} {
		data, err := os.ReadFile(filepath.Join(root, f.path))
		if err != nil {
			continue
		}
		text := string(data)
		var v string
		var ok bool
		switch {
		case f.path == "etc/os-release":
			if id, found := findByKey(text, "ID"); !found || !slices.Contains(known, id) {
				continue
			}
			v, ok = findByKey(text, "VERSION_ID")
		case f.prefix != "":
			v, ok = findPrefixedVersion(text, f.prefix)
		default:
			v, ok = strings.TrimSpace(text), true
		}
		if !ok {
			return "Unknown"
		}
		return versionText(v)
	}
	return "Unknown"
}

func locale() *string {
	for _, name := range []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LANG"} {
		// sys-locale uses std::env::var on the entire value before
		// splitting LANGUAGE, falling through on non-Unicode bytes.
		if v := os.Getenv(name); v != "" && utf8.ValidString(v) {
			if name == "LANGUAGE" {
				v, _, _ = strings.Cut(v, ":")
			}
			v = posixToBCP47(v)
			return &v
		}
	}
	return nil
}

func posixToBCP47(v string) string {
	if i := strings.IndexAny(v, ".@"); i >= 0 {
		v = v[:i]
	}
	return strings.ReplaceAll(v, "_", "-")
}

func hostname() string {
	name, _ := os.Hostname() // uname, as in Rust
	return name
}
