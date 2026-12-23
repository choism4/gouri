//go:build !linux || android

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import "errors"

func loadGTK() (*gtkAPI, error) { return nil, errors.New("GTK backend requires Linux") }
