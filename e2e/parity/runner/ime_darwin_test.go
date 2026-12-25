package main

import (
	"errors"
	"testing"
)

func TestChooseWaitsForTheRequestedSource(t *testing.T) {
	saved := sources
	defer func() { sources = saved }()
	checks := 0
	sources = func(args ...string) (string, error) {
		switch args[0] {
		case "select":
			return "", nil
		case "current":
			checks++
			if checks == 1 {
				return "previous", nil
			}
			return koreanTwoSet, nil
		}
		t.Fatalf("unexpected call %v", args)
		return "", nil
	}
	if err := choose(koreanTwoSet); err != nil || checks != 2 {
		t.Errorf("after %d checks: %v", checks, err)
	}
}

// TestAFailingInputSourceProcessBlocks: a machine that does not even tell its
// input sources is a reason to give in the report, not a missing recording.
func TestAFailingInputSourceProcessBlocks(t *testing.T) {
	saved := sources
	defer func() { sources = saved }()
	for _, failing := range []string{"list", "current"} {
		sources = func(args ...string) (string, error) {
			switch args[0] {
			case failing:
				return "", errors.New("exit status 1")
			case "list":
				return koreanMethod + " enabled\n" + koreanTwoSet + " enabled", nil
			}
			t.Errorf("%s fails, but %v is asked", failing, args)
			return "", nil
		}
		if err := koreanIME(nil, &undo{}); !errors.As(err, new(constraint)) {
			t.Errorf("%s: %v does not block", failing, err)
		}
	}
}
