# The public menus and tray icons on the port, with real windows

One program, built twice. Without a tag `pkg/plugin/menu` and `pkg/plugin/tray` use the backends of today,
with `gouri_port` they use `internal/desktopadapter` and through it the port of Tauri. The program opens windows, clicks menu items,
presses real keys, and checks after each step which events came and in which order. The expected events are the
same for both builds.

The steps: a click on an item, a click on a check item, the key of an item with the focus in the page and
outside of it, a menu for one window, a click after the other window is closed, a choice in a context menu, a
new menu bar while a context menu is open, and the end of the application with an open context menu. A tray icon is
clicked with the mouse: a left click, a choice from its menu, another menu, and a removal inside its own click.
`-tray=false` leaves it out, for a taskbar that hides new icons.

`-menu-keys=false` turns off `desktopadapter.Options.MenuKeysFromPage`. Then the page gets the key on Windows
and the item is not reported, as in Tauri. Without the flag it is the other way round. The key that follows a
focus on the frame is one of the page too then: wry hands the focus of the frame to the web view. On macOS the
page gets the key first and the item after it, as in recordings of a real Tauri application. The port does the
same; the build of today has the same expectation, but no run has shown its order yet.

`-front` only says which window is in front. `-escape` ends the run with Escape even if the context menu has
closed by itself. The workflow uses both to find out what keeps the next program from the front on Server 2022.
A program whose first click does not bring it there says what was in front and what the click met, clicks again so
that the later steps still run, and fails.

Not covered: Linux, because the web view of the port is not connected there yet; keys of the predefined items;
what a menu looks like. On macOS a click is `performActionForItemAtIndex:`, on Windows the `WM_COMMAND` that a
click sends, so no mouse opens the bar.

**It opens windows and sends input. Run it on a hosted runner, never on someone's own machine.** It refuses to
start without `GOURI_GUI_TESTS=1`. `.github/workflows/menu-adapter.yml` runs it.
