// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from mac-notification-sys 0.6.16, src/error.rs.

package macnotificationsys

import "fmt"

// ApplicationErrorKind identifies an error setting the Bundle Identifier.
type ApplicationErrorKind int

const (
	ApplicationErrorAlreadySet ApplicationErrorKind = iota
	ApplicationErrorCouldNotSet
)

// ApplicationError mirrors mac_notification_sys::error::ApplicationError.
type ApplicationError struct {
	Kind ApplicationErrorKind
	Name string
}

func (e ApplicationError) Error() string {
	switch e.Kind {
	case ApplicationErrorAlreadySet:
		return fmt.Sprintf("Application '%s' can only be set once.", e.Name)
	case ApplicationErrorCouldNotSet:
		return fmt.Sprintf("Could not set application '%s', using default \"com.apple.Terminal\"", e.Name)
	default:
		return e.Name
	}
}

// NotificationErrorKind identifies an NSUserNotificationCenter error.
type NotificationErrorKind int

const (
	NotificationErrorScheduleInThePast NotificationErrorKind = iota
	NotificationErrorUnableToSchedule
	NotificationErrorUnableToDeliver
)

// NotificationError mirrors mac_notification_sys::error::NotificationError.
type NotificationError struct {
	Kind NotificationErrorKind
}

func (e NotificationError) Error() string {
	switch e.Kind {
	case NotificationErrorScheduleInThePast:
		return "Can not schedule notification in the past"
	case NotificationErrorUnableToSchedule:
		return "Could not schedule notification"
	case NotificationErrorUnableToDeliver:
		return "Could not deliver notification"
	default:
		return "notification error"
	}
}

// Error mirrors mac_notification_sys::error::Error.
type Error struct {
	Application  *ApplicationError
	Notification *NotificationError
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Application != nil {
		return e.Application.Error()
	}
	if e.Notification != nil {
		return e.Notification.Error()
	}
	return "notification error"
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	if e.Application != nil {
		return *e.Application
	}
	if e.Notification != nil {
		return *e.Notification
	}
	return nil
}

func applicationError(kind ApplicationErrorKind, name string) error {
	return &Error{Application: &ApplicationError{Kind: kind, Name: name}}
}

func notificationError(kind NotificationErrorKind) error {
	return &Error{Notification: &NotificationError{Kind: kind}}
}
