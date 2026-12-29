-- Copyright 2019-2024 Tauri Programme within The Commons Conservancy
-- SPDX-License-Identifier: Apache-2.0 OR MIT
-- Adapted from tauri-bundler 2.10.6, src/bundle/macos/dmg/template.applescript.
-- The file names and layout are arguments. None are interpolated into the script.

on run argv
    set volumeName to item 1 of argv
    set appFile to item 2 of argv
    set bgFileName to item 3 of argv
    set leftEdge to (item 4 of argv) as integer
    set topEdge to (item 5 of argv) as integer
    set rightEdge to leftEdge + ((item 6 of argv) as integer)
    set bottomEdge to topEdge + ((item 7 of argv) as integer)
    set appX to (item 8 of argv) as integer
    set appY to (item 9 of argv) as integer
    set linkX to (item 10 of argv) as integer
    set linkY to (item 11 of argv) as integer
    tell application "Finder"
        tell disk volumeName
            open
            tell container window
                set current view to icon view
                set toolbar visible to false
                set statusbar visible to false
                set the bounds to {leftEdge, topEdge, rightEdge, bottomEdge}
                if bgFileName is not "" then set position of every item to {rightEdge + 100, 100}
            end tell
            set opts to the icon view options of container window
            tell opts
                set icon size to 128
                set text size to 16
                set arrangement to not arranged
            end tell
            if bgFileName is not "" then set background picture of opts to file (".background:" & bgFileName)
            set position of item appFile to {appX, appY}
            set the extension hidden of item appFile to true
            set position of item "Applications" to {linkX, linkY}
            close
            open
            delay 1
            tell container window
                set statusbar visible to false
                set the bounds to {leftEdge, topEdge, rightEdge - 10, bottomEdge - 10}
            end tell
        end tell
        delay 1
        tell disk volumeName
            tell container window
                set statusbar visible to false
                set the bounds to {leftEdge, topEdge, rightEdge, bottomEdge}
            end tell
        end tell
        delay 3
    end tell
end run
