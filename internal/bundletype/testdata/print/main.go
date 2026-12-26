// Command print writes the kind of installer that it came in.
package main

import (
	"fmt"

	"github.com/choism4/gouri/internal/bundletype"
)

func main() { fmt.Print(bundletype.Name(), " ", bundletype.Mark()) }
