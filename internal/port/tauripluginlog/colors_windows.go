package tauripluginlog

import "syscall"

var setConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

// enableColors is set_virtual_terminal(true) of the crate colored: the console then follows the codes of ANSI. Without a
// console it does nothing.
func enableColors() {
	const enableVirtualTerminalProcessing = 0x0004
	var mode uint32
	if syscall.GetConsoleMode(syscall.Stdout, &mode) == nil && mode&enableVirtualTerminalProcessing == 0 {
		_, _, _ = setConsoleMode.Call(uintptr(syscall.Stdout), uintptr(mode|enableVirtualTerminalProcessing))
	}
}
