//go:build darwin && !ios

package open

import "testing"

func TestCommands(t *testing.T) {
	same(t, args(commands("-aCalculator")), [][]string{{"/usr/bin/open", "--", "-aCalculator"}})
	same(t, withCommand("-aCalculator", "Preview").Args, []string{"/usr/bin/open", "-a", "Preview", "--", "-aCalculator"})
}
