package tauripluginhaptics

import (
	"encoding/json"
	"testing"
)

func TestHapticsVariants(t *testing.T) {
	for _, tc := range []struct {
		v    ImpactFeedbackStyle
		want string
	}{
		{ImpactLight, "light"}, {ImpactMedium, "medium"}, {ImpactHeavy, "heavy"}, {ImpactSoft, "soft"}, {ImpactRigid, "rigid"},
	} {
		raw, err := json.Marshal(tc.v)
		var got ImpactFeedbackStyle
		if err != nil || string(raw) != `"`+tc.want+`"` || json.Unmarshal(raw, &got) != nil || got != tc.v {
			t.Fatal(tc, got, err, string(raw))
		}
	}
	for _, tc := range []struct {
		v    NotificationFeedbackType
		want string
	}{
		{FeedbackSuccess, "success"}, {FeedbackWarning, "warning"}, {FeedbackError, "error"},
	} {
		raw, err := json.Marshal(tc.v)
		var got NotificationFeedbackType
		if err != nil || string(raw) != `"`+tc.want+`"` || json.Unmarshal(raw, &got) != nil || got != tc.v {
			t.Fatal(tc, got, err, string(raw))
		}
	}
	var style ImpactFeedbackStyle
	var notice NotificationFeedbackType
	if style != ImpactMedium || notice != FeedbackSuccess {
		t.Fatal(style, notice)
	}
	for _, dst := range []any{&style, &notice} {
		if err := json.Unmarshal([]byte(`"unknown"`), dst); err == nil {
			t.Fatal("accepted unknown variant")
		}
	}
	for _, v := range []any{ImpactFeedbackStyle(99), NotificationFeedbackType(99)} {
		if _, err := json.Marshal(v); err == nil {
			t.Fatal("encoded invalid variant", v)
		}
	}
}
