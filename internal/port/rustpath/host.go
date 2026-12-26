package rustpath

import "runtime"

// Host has the rules of the system that the program runs on.
var Host = func() System {
	if runtime.GOOS == "windows" {
		return Windows
	}
	return Unix
}()
