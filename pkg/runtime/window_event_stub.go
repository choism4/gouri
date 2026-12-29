//go:build (!darwin || ios) && !windows && (!linux || android)

package runtime

type stateOption struct{}

// WindowEvent lets AppOptions remain portable. Only desktop systems have
// concrete window events and a dispatcher that creates them.
type WindowEvent interface{ windowEvent() }

// TrayIconEvent keeps AppOptions portable across desktop and mobile builds.
type TrayIconEvent interface{ trayIconEvent() }
