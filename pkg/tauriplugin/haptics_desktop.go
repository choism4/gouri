//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import haptics "github.com/choism4/gouri/internal/port/tauripluginhaptics"

// HapticsFor is HapticsExt::haptics. Register Haptics() on the application.
// Calls succeed on desktop without vibrating.
func HapticsFor(app Manager) (*HapticsService, error) {
	h, _, err := find[*haptics.Haptics](app, "haptics")
	return h, err
}

type (
	HapticsService           = haptics.Haptics
	ImpactFeedbackStyle      = haptics.ImpactFeedbackStyle
	NotificationFeedbackType = haptics.NotificationFeedbackType
)

const (
	ImpactLight  = haptics.ImpactLight
	ImpactMedium = haptics.ImpactMedium
	ImpactHeavy  = haptics.ImpactHeavy
	ImpactSoft   = haptics.ImpactSoft
	ImpactRigid  = haptics.ImpactRigid

	FeedbackSuccess = haptics.FeedbackSuccess
	FeedbackWarning = haptics.FeedbackWarning
	FeedbackError   = haptics.FeedbackError
)
