//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"encoding/json"

	bio "github.com/choism4/gouri/internal/port/tauripluginbiometric"
	"github.com/choism4/gouri/internal/portcommand"
)

// BiometricFor is BiometricExt::biometric for desktop applications with
// the biometric plugin registered. Desktop support starts with version 2.5.
func BiometricFor(app Manager) (*BiometricService, error) {
	b, _, err := find[*bio.Biometric](app, "biometric")
	return (*BiometricService)(b), err
}

type BiometricService bio.Biometric
type (
	BiometricAuthOptions  = bio.AuthOptions
	BiometryType          = bio.BiometryType
	BiometricStatus       = bio.Status
	BiometricCipherResult = bio.CipherResult
)

const (
	BiometryNone    = bio.BiometryNone
	BiometryTouchID = bio.BiometryTouchID
	BiometryFaceID  = bio.BiometryFaceID
)

// Status reports the availability of biometric authentication.
func (b *BiometricService) Status() (BiometricStatus, error) {
	return (*bio.Biometric)(b).Status(), nil
}

// Authenticate waits for the platform response. Use it from an async
// command. Returning the error directly preserves the plugin's JSON
// rejection. Error() gives the corresponding Rust display string.
func (b *BiometricService) Authenticate(reason string, options BiometricAuthOptions) error {
	problem := (*bio.Biometric)(b).Authenticate(reason, options)
	if problem == nil {
		return nil
	}
	raw, err := json.Marshal(problem)
	if err != nil {
		return err
	}
	return portcommand.Rejection{RawMessage: raw, Message: problem.Error()}
}
