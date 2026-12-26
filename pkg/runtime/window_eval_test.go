package runtime

import (
	"strings"
	"testing"
)

func TestWindowEvalWithoutTheWindow(t *testing.T) {
	if err := WindowEval(nil)("main", "1"); err == nil || !strings.Contains(err.Error(), `window "main" not found`) {
		t.Error(err)
	}
}
