// Package desktop holds the images embedded into the desktop client. It is
// apart from package assets, so binaries without a window (the web gateway,
// the server) do not carry them.
package desktop

import _ "embed"

// Logo is the application icon, PNG. The frontend imports the same file.
//
//go:embed logo.png
var Logo []byte

// TrayIconDark is the dark tray mark, for a light taskbar.
//
//go:embed sonoryx-tray-dark.ico
var TrayIconDark []byte

// TrayIconLight is the light tray mark, for a dark taskbar.
//
//go:embed sonoryx-tray-light.ico
var TrayIconLight []byte
