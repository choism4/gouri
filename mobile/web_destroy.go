//go:build !ios

package main

import (
	"errors"
	w "github.com/choism4/gouri/internal/port/wry/android"
)

// This is the complete UI teardown sequence after borrowing the JNI frame.
// Keep the diagnostic in the destroy message, outside ordinary queue limits.
func destroyWebView(views *w.MainPipe, e w.Env, activity w.Ref, id string, same func(w.Ref) bool, after func()) error {
	key, err := e.Call(activity, "getId", "()I")
	if err != nil {
		return err
	}
	changing, err := e.Call(activity, "isChangingConfigurations", "()Z")
	if err != nil {
		return err
	}
	err = views.DestroyObserved(w.ActivityID(key.Int), id, changing.Int != 0, same, after)
	if errors.Is(err, w.ErrGone) {
		return nil
	}
	return err
}
