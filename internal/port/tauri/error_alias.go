// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Keep error types shared with event without an import cycle.
package tauri

import "github.com/choism4/gouri/internal/port/tauri/taurierr"

type Error = taurierr.Error
type ErrorKind = taurierr.ErrorKind
type SetupError = taurierr.SetupError

func NewIllegalEventNameError(name string) *Error { return taurierr.NewIllegalEventNameError(name) }

const (
	ErrKindRuntime                       = taurierr.ErrKindRuntime
	ErrKindWindowLabelAlreadyExists      = taurierr.ErrKindWindowLabelAlreadyExists
	ErrKindWebviewLabelAlreadyExists     = taurierr.ErrKindWebviewLabelAlreadyExists
	ErrKindCannotReparentWebviewWindow   = taurierr.ErrKindCannotReparentWebviewWindow
	ErrKindAssetNotFound                 = taurierr.ErrKindAssetNotFound
	ErrKindJson                          = taurierr.ErrKindJson
	ErrKindIo                            = taurierr.ErrKindIo
	ErrKindInvalidIcon                   = taurierr.ErrKindInvalidIcon
	ErrKindInvalidArgs                   = taurierr.ErrKindInvalidArgs
	ErrKindSetup                         = taurierr.ErrKindSetup
	ErrKindPluginInitialization          = taurierr.ErrKindPluginInitialization
	ErrKindInvalidUrl                    = taurierr.ErrKindInvalidUrl
	ErrKindJoinError                     = taurierr.ErrKindJoinError
	ErrKindIsolationPattern              = taurierr.ErrKindIsolationPattern
	ErrKindInvalidWebviewUrl             = taurierr.ErrKindInvalidWebviewUrl
	ErrKindGlobPattern                   = taurierr.ErrKindGlobPattern
	ErrKindImage                         = taurierr.ErrKindImage
	ErrKindInvalidWindowHandle           = taurierr.ErrKindInvalidWindowHandle
	ErrKindJni                           = taurierr.ErrKindJni
	ErrKindFailedToReceiveMessage        = taurierr.ErrKindFailedToReceiveMessage
	ErrKindMenu                          = taurierr.ErrKindMenu
	ErrKindBadMenuIcon                   = taurierr.ErrKindBadMenuIcon
	ErrKindTray                          = taurierr.ErrKindTray
	ErrKindBadTrayIcon                   = taurierr.ErrKindBadTrayIcon
	ErrKindNoParent                      = taurierr.ErrKindNoParent
	ErrKindNoExtension                   = taurierr.ErrKindNoExtension
	ErrKindNoBasename                    = taurierr.ErrKindNoBasename
	ErrKindNonUtf8Path                   = taurierr.ErrKindNonUtf8Path
	ErrKindCurrentDir                    = taurierr.ErrKindCurrentDir
	ErrKindUnknownPath                   = taurierr.ErrKindUnknownPath
	ErrKindInvalidAppDirectoriesOverride = taurierr.ErrKindInvalidAppDirectoriesOverride
	ErrKindPluginInvoke                  = taurierr.ErrKindPluginInvoke
	ErrKindWindowNotFound                = taurierr.ErrKindWindowNotFound
	ErrKindBadResourceId                 = taurierr.ErrKindBadResourceId
	ErrKindAnyhow                        = taurierr.ErrKindAnyhow
	ErrKindWebviewNotFound               = taurierr.ErrKindWebviewNotFound
	ErrKindUnstableFeatureNotSupported   = taurierr.ErrKindUnstableFeatureNotSupported
	ErrKindCannotDeserializeScope        = taurierr.ErrKindCannotDeserializeScope
	ErrKindRawHandleError                = taurierr.ErrKindRawHandleError
	ErrKindCsprng                        = taurierr.ErrKindCsprng
	ErrKindInvokeKey                     = taurierr.ErrKindInvokeKey
	ErrKindIllegalEventName              = taurierr.ErrKindIllegalEventName
	ErrKindTokioOneshotRecv              = taurierr.ErrKindTokioOneshotRecv
	ErrKindUnexpectedMenuKind            = taurierr.ErrKindUnexpectedMenuKind
	ErrKindImageFromResource             = taurierr.ErrKindImageFromResource
)
