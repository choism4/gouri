// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/macos/mod.rs, the two tables of names.

package macos

import "github.com/choism4/gouri/internal/port/muda"

// selector is PredefinedMenuItemType::selector, empty for None.
func selector(kind muda.PredefinedKind) sel { return selectors[kind] }

var selectors = map[muda.PredefinedKind]sel{
	muda.PredefinedCopy:               "copy:",
	muda.PredefinedCut:                "cut:",
	muda.PredefinedPaste:              "paste:",
	muda.PredefinedPasteAndMatchStyle: "pasteAsPlainText:",
	muda.PredefinedDelete:             "delete:",
	muda.PredefinedSelectAll:          "selectAll:",
	muda.PredefinedUndo:               "undo:",
	muda.PredefinedRedo:               "redo:",
	muda.PredefinedMinimize:           "performMiniaturize:",
	muda.PredefinedMaximize:           "performZoom:",
	muda.PredefinedActualSize:         "actualSize:",
	muda.PredefinedZoomIn:             "zoomIn:",
	muda.PredefinedZoomOut:            "zoomOut:",
	muda.PredefinedFullscreen:         "toggleFullScreen:",
	muda.PredefinedHide:               "hide:",
	muda.PredefinedHideOthers:         "hideOtherApplications:",
	muda.PredefinedShowAll:            "unhideAllApplications:",
	muda.PredefinedCloseWindow:        "performClose:",
	muda.PredefinedQuit:               "terminate:",
	muda.PredefinedAbout:              selCustomShowAboutPanel,
	muda.PredefinedBringAllToFront:    "arrangeInFront:",
	muda.PredefinedStartSpeaking:      "startSpeaking:",
	muda.PredefinedStopSpeaking:       "stopSpeaking:",
	muda.PredefinedStartDictation:     "startDictation:",
	muda.PredefinedEmojiAndSymbols:    "orderFrontCharacterPalette:",
}

// namedImg is NativeIcon::named_img: the symbol of the constant with the name of the image.
func namedImg(icon muda.NativeIcon) string { return namedImgs[icon] }

// NativeImageSymbol is the AppKit NSImageName constant used by both
// menus and tray icons. Only the menu path resizes the shared image.
func NativeImageSymbol(icon muda.NativeIcon) string { return namedImg(icon) }

var namedImgs = map[muda.NativeIcon]string{
	muda.NativeIconAdd:                      "NSImageNameAddTemplate",
	muda.NativeIconStatusAvailable:          "NSImageNameStatusAvailable",
	muda.NativeIconStatusUnavailable:        "NSImageNameStatusUnavailable",
	muda.NativeIconStatusPartiallyAvailable: "NSImageNameStatusPartiallyAvailable",
	muda.NativeIconAdvanced:                 "NSImageNameAdvanced",
	muda.NativeIconBluetooth:                "NSImageNameBluetoothTemplate",
	muda.NativeIconBookmarks:                "NSImageNameBookmarksTemplate",
	muda.NativeIconCaution:                  "NSImageNameCaution",
	muda.NativeIconColorPanel:               "NSImageNameColorPanel",
	muda.NativeIconColumnView:               "NSImageNameColumnViewTemplate",
	muda.NativeIconComputer:                 "NSImageNameComputer",
	muda.NativeIconEnterFullScreen:          "NSImageNameEnterFullScreenTemplate",
	muda.NativeIconEveryone:                 "NSImageNameEveryone",
	muda.NativeIconExitFullScreen:           "NSImageNameExitFullScreenTemplate",
	muda.NativeIconFlowView:                 "NSImageNameFlowViewTemplate",
	muda.NativeIconFolder:                   "NSImageNameFolder",
	muda.NativeIconFolderBurnable:           "NSImageNameFolderBurnable",
	muda.NativeIconFolderSmart:              "NSImageNameFolderSmart",
	muda.NativeIconFollowLinkFreestanding:   "NSImageNameFollowLinkFreestandingTemplate",
	muda.NativeIconFontPanel:                "NSImageNameFontPanel",
	muda.NativeIconGoLeft:                   "NSImageNameGoLeftTemplate",
	muda.NativeIconGoRight:                  "NSImageNameGoRightTemplate",
	muda.NativeIconHome:                     "NSImageNameHomeTemplate",
	muda.NativeIconIChatTheater:             "NSImageNameIChatTheaterTemplate",
	muda.NativeIconIconView:                 "NSImageNameIconViewTemplate",
	muda.NativeIconInfo:                     "NSImageNameInfo",
	muda.NativeIconInvalidDataFreestanding:  "NSImageNameInvalidDataFreestandingTemplate",
	muda.NativeIconLeftFacingTriangle:       "NSImageNameLeftFacingTriangleTemplate",
	muda.NativeIconListView:                 "NSImageNameListViewTemplate",
	muda.NativeIconLockLocked:               "NSImageNameLockLockedTemplate",
	muda.NativeIconLockUnlocked:             "NSImageNameLockUnlockedTemplate",
	muda.NativeIconMenuMixedState:           "NSImageNameMenuMixedStateTemplate",
	muda.NativeIconMenuOnState:              "NSImageNameMenuOnStateTemplate",
	muda.NativeIconMobileMe:                 "NSImageNameMobileMe",
	muda.NativeIconMultipleDocuments:        "NSImageNameMultipleDocuments",
	muda.NativeIconNetwork:                  "NSImageNameNetwork",
	muda.NativeIconPath:                     "NSImageNamePathTemplate",
	muda.NativeIconPreferencesGeneral:       "NSImageNamePreferencesGeneral",
	muda.NativeIconQuickLook:                "NSImageNameQuickLookTemplate",
	muda.NativeIconRefreshFreestanding:      "NSImageNameRefreshFreestandingTemplate",
	muda.NativeIconRefresh:                  "NSImageNameRefreshTemplate",
	muda.NativeIconRemove:                   "NSImageNameRemoveTemplate",
	muda.NativeIconRevealFreestanding:       "NSImageNameRevealFreestandingTemplate",
	muda.NativeIconRightFacingTriangle:      "NSImageNameRightFacingTriangleTemplate",
	muda.NativeIconShare:                    "NSImageNameShareTemplate",
	muda.NativeIconSlideshow:                "NSImageNameSlideshowTemplate",
	muda.NativeIconSmartBadge:               "NSImageNameSmartBadgeTemplate",
	muda.NativeIconStatusNone:               "NSImageNameStatusNone",
	muda.NativeIconStopProgressFreestanding: "NSImageNameStopProgressFreestandingTemplate",
	muda.NativeIconStopProgress:             "NSImageNameStopProgressTemplate",
	muda.NativeIconTrashEmpty:               "NSImageNameTrashEmpty",
	muda.NativeIconTrashFull:                "NSImageNameTrashFull",
	muda.NativeIconUser:                     "NSImageNameUser",
	muda.NativeIconUserAccounts:             "NSImageNameUserAccounts",
	muda.NativeIconUserGroup:                "NSImageNameUserGroup",
	muda.NativeIconUserGuest:                "NSImageNameUserGuest",
}
