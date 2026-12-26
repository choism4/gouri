// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/backend/macos/message_dialog.rs and utils/user_alert.rs.

package rfd

const (
	alertStyleWarning       = 0
	alertStyleInformational = 1
	alertStyleCritical      = 2

	alertFirstButtonReturn = 1000

	userNotificationStop    = 0
	userNotificationNote    = 1
	userNotificationCaution = 2

	userNotificationCancelResponse = 3
)

// alertStyle is the NSAlertStyle of Alert::new.
func alertStyle(level MessageLevel) int {
	switch level {
	case Warning:
		return alertStyleWarning
	case Error:
		return alertStyleCritical
	default:
		return alertStyleInformational
	}
}

// alertLevel is the level of UserAlert::new.
func alertLevel(level MessageLevel) uintptr {
	switch level {
	case Warning:
		return userNotificationCaution
	case Error:
		return userNotificationStop
	default:
		return userNotificationNote
	}
}

// alertButtons are the titles of Alert::new. The first is on the right and answers to Return. AppKit gives
// Escape to a button that is called Cancel, and to no other.
func alertButtons(b MessageButtons) []string {
	switch b.Kind {
	case OkCancel:
		return []string{"OK", "Cancel"}
	case YesNo:
		return []string{"Yes", "No"}
	case YesNoCancel:
		return []string{"Yes", "No", "Cancel"}
	case OkCustom:
		return []string{b.Labels[0]}
	case OkCancelCustom:
		return []string{b.Labels[0], b.Labels[1]}
	case YesNoCancelCustom:
		return []string{b.Labels[0], b.Labels[1], b.Labels[2]}
	default:
		return []string{"OK"}
	}
}

// userAlertButtons are the titles of UserAlert::new. Without one, the system says OK in its own language or has no
// such button.
func userAlertButtons(b MessageButtons) (titles [3]*string) {
	for i, title := range alertButtons(b) {
		titles[i] = &title
	}
	if b.Kind == Ok || b.Kind == OkCancel {
		titles[0] = nil
	}
	return titles
}

// alertResult is dialog_result, and the end of UserAlert::run: index counts the buttons from the first.
func alertResult(b MessageButtons, index int) MessageDialogResult {
	if answers := b.answers(); index >= 0 && index < len(answers) {
		return answers[index]
	}
	return MessageDialogResult{Kind: ResultCancel}
}
