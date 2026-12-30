//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"github.com/choism4/gouri/internal/port/tauri"
	geo "github.com/choism4/gouri/internal/port/tauriplugingeolocation"
)

// GeolocationFor is GeolocationExt::geolocation. Register Geolocation()
// on the application. Desktop services do not access location hardware.
func GeolocationFor(app Manager) (*GeolocationService, error) {
	g, _, err := find[*geo.Geolocation](app, "geolocation")
	return g, err
}

type (
	GeolocationService       = geo.Geolocation
	PositionOptions          = geo.PositionOptions
	LocationPosition         = geo.Position
	Coordinates              = geo.Coordinates
	WatchEvent               = geo.WatchEvent
	LocationPermission       = geo.PermissionType
	LocationPermissionStatus = geo.PermissionStatus
	PermissionState          = tauri.PermissionState
)

const (
	Location                      LocationPermission = "location"
	CoarseLocation                LocationPermission = "coarseLocation"
	PermissionPrompt                                 = tauri.PermissionPrompt
	PermissionGranted                                = tauri.PermissionGranted
	PermissionDenied                                 = tauri.PermissionDenied
	PermissionPromptWithRationale                    = tauri.PermissionPromptWithRationale
)
