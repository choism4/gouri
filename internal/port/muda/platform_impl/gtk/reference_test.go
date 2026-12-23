// SPDX-License-Identifier: Apache-2.0 OR MIT
package gtk

import (
	"os"
	"strings"
	"testing"
)

func TestMnemonicRecording(t *testing.T) {
	data, err := os.ReadFile("testdata/probe/mnemonic.tsv")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(rows) != 1024 {
		t.Fatal(len(rows))
	}
	for _, line := range rows {
		p := strings.Split(line, "\t")
		if len(p) != 3 || ToGTK(p[0]) != p[1] || FromGTK(p[0]) != p[2] {
			t.Fatal(line)
		}
	}
}
