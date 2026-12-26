// Copyright (c) 2023-2025 Sean McArthur
// SPDX-License-Identifier: MIT

package reqwest

import "github.com/choism4/gouri/internal/port/windowsregistry"

// addSystem is win::with_system.
func (p *proxies) addSystem() {
	settings, err := windowsregistry.CurrentUser.Open(`Software\Microsoft\Windows\CurrentVersion\Internet Settings`, windowsregistry.Read)
	if err != nil {
		return
	}
	defer settings.Close()
	if on, err := settings.Uint32("ProxyEnable"); err != nil || on == 0 {
		return
	}
	value := func(name string) *string {
		if text, err := settings.String(name); err == nil {
			return &text
		}
		return nil
	}
	p.addRegistry(value("ProxyServer"), value("ProxyOverride"))
}
