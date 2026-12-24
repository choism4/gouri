package main

import (
	"slices"
	"testing"
)

// A project that gouri init makes builds without go mod tidy only if it requires what Gouri requires.
func TestInitRequiresWhatGouriRequires(t *testing.T) {
	if want := readIndirectRequires(repoRootDir(t)); !slices.Equal(gouriRequires, want) {
		t.Fatalf("gouriRequires = %q, go.mod has %q", gouriRequires, want)
	}
}
