// SPDX-License-Identifier: Apache-2.0 OR MIT

package executable

import (
	"os"
	"testing"
)

func TestPath(t *testing.T) {
	got, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	mine, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	started, err := os.Stat(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(mine, started) {
		t.Errorf("%s is not %s", got, os.Args[0])
	}
}
