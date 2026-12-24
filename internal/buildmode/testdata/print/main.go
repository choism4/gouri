// Command print shows what a program knows about its own build.
package main

import (
	"fmt"

	"github.com/choism4/gouri/internal/buildmode"
)

func main() {
	fmt.Print(buildmode.Production(), " ", buildmode.Development(), " ", buildmode.EnvDevURL())
}
