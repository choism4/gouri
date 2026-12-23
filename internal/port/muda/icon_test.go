// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package muda

import "testing"

func TestNativeIconFreedesktopNames(t *testing.T) {
	cases := []struct {
		n    NativeIconValue
		win  bool
		want string
	}{
		{NativeIconFromKind(NativeIconAdd), false, "list-add-symbolic"},
		{NativeIconFromKind(NativeIconAdvanced), false, "preferences-system-symbolic"},
		{NativeIconFromKind(NativeIconBluetooth), false, "bluetooth-symbolic"},
		{NativeIconFromKind(NativeIconBookmarks), false, "user-bookmarks-symbolic"},
		{NativeIconFromKind(NativeIconCaution), false, "dialog-warning-symbolic"},
		{NativeIconFromKind(NativeIconColorPanel), false, "applications-graphics-symbolic"},
		{NativeIconFromKind(NativeIconColumnView), false, "view-list-symbolic"},
		{NativeIconFromKind(NativeIconComputer), false, "computer-symbolic"},
		{NativeIconFromKind(NativeIconEnterFullScreen), false, "view-fullscreen-symbolic"},
		{NativeIconFromKind(NativeIconEveryone), false, "system-users-symbolic"},
		{NativeIconFromKind(NativeIconExitFullScreen), false, "view-restore-symbolic"},
		{NativeIconFromKind(NativeIconFlowView), false, "view-grid-symbolic"},
		{NativeIconFromKind(NativeIconFolder), false, "folder-symbolic"},
		{NativeIconFromKind(NativeIconFolderBurnable), false, "media-optical-symbolic"},
		{NativeIconFromKind(NativeIconFolderSmart), false, "folder-saved-search-symbolic"},
		{NativeIconFromKind(NativeIconFollowLinkFreestanding), false, "insert-link-symbolic"},
		{NativeIconFromKind(NativeIconFontPanel), false, "preferences-desktop-font-symbolic"},
		{NativeIconFromKind(NativeIconGoLeft), false, "go-previous-symbolic"},
		{NativeIconFromKind(NativeIconGoRight), false, "go-next-symbolic"},
		{NativeIconFromKind(NativeIconHome), false, "user-home-symbolic"},
		{NativeIconFromKind(NativeIconIChatTheater), false, "camera-video-symbolic"},
		{NativeIconFromKind(NativeIconIconView), false, "view-grid-symbolic"},
		{NativeIconFromKind(NativeIconInfo), false, "dialog-information-symbolic"},
		{NativeIconFromKind(NativeIconInvalidDataFreestanding), false, "dialog-error-symbolic"},
		{NativeIconFromKind(NativeIconLeftFacingTriangle), false, "pan-start-symbolic"},
		{NativeIconFromKind(NativeIconListView), false, "view-list-symbolic"},
		{NativeIconFromKind(NativeIconLockLocked), false, "changes-prevent-symbolic"},
		{NativeIconFromKind(NativeIconLockUnlocked), false, "changes-allow-symbolic"},
		{NativeIconFromKind(NativeIconMenuMixedState), false, "list-remove-symbolic"},
		{NativeIconFromKind(NativeIconMenuOnState), false, "object-select-symbolic"},
		{NativeIconFromKind(NativeIconMobileMe), false, "network-server-symbolic"},
		{NativeIconFromKind(NativeIconMultipleDocuments), false, "edit-copy-symbolic"},
		{NativeIconFromKind(NativeIconNetwork), false, "network-workgroup-symbolic"},
		{NativeIconFromKind(NativeIconPath), false, "document-open-recent-symbolic"},
		{NativeIconFromKind(NativeIconPreferencesGeneral), false, "preferences-system-symbolic"},
		{NativeIconFromKind(NativeIconQuickLook), false, "document-preview-symbolic"},
		{NativeIconFromKind(NativeIconRefreshFreestanding), false, "view-refresh-symbolic"},
		{NativeIconFromKind(NativeIconRefresh), false, "view-refresh-symbolic"},
		{NativeIconFromKind(NativeIconRemove), false, "list-remove-symbolic"},
		{NativeIconFromKind(NativeIconRevealFreestanding), false, "folder-open-symbolic"},
		{NativeIconFromKind(NativeIconRightFacingTriangle), false, "pan-end-symbolic"},
		{NativeIconFromKind(NativeIconShare), false, "emblem-shared-symbolic"},
		{NativeIconFromKind(NativeIconSlideshow), false, "view-presentation-symbolic"},
		{NativeIconFromKind(NativeIconSmartBadge), false, "emblem-favorite-symbolic"},
		{NativeIconFromKind(NativeIconStatusAvailable), false, "user-available-symbolic"},
		{NativeIconFromKind(NativeIconStatusNone), false, "user-offline-symbolic"},
		{NativeIconFromKind(NativeIconStatusPartiallyAvailable), false, "user-idle-symbolic"},
		{NativeIconFromKind(NativeIconStatusUnavailable), false, "user-busy-symbolic"},
		{NativeIconFromKind(NativeIconStopProgressFreestanding), false, "process-stop-symbolic"},
		{NativeIconFromKind(NativeIconStopProgress), false, "process-stop-symbolic"},
		{NativeIconFromKind(NativeIconTrashEmpty), false, "user-trash-symbolic"},
		{NativeIconFromKind(NativeIconTrashFull), false, "user-trash-full-symbolic"},
		{NativeIconFromKind(NativeIconUser), false, "avatar-default-symbolic"},
		{NativeIconFromKind(NativeIconUserAccounts), false, "system-users-symbolic"},
		{NativeIconFromKind(NativeIconUserGroup), false, "system-users-symbolic"},
		{NativeIconFromKind(NativeIconUserGuest), false, "avatar-default-symbolic"},
		{NativeIconFromName("custom-sym"), false, "custom-sym"},
		{NativeIconFromID(42), true, "unknown"},
	}
	for _, tc := range cases {
		if got := tc.n.FreedesktopName(tc.win); got != tc.want {
			t.Errorf("FreedesktopName(%+v, win=%v) = %q, want %q", tc.n, tc.win, got, tc.want)
		}
	}
}
