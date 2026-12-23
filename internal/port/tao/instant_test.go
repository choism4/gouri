package tao

import (
	"math"
	"testing"
	"time"
)

func TestInstant(t *testing.T) {
	now := InstantNow()
	if now.Compare(Instant{}) < 0 {
		t.Error("the zero Instant is after now")
	}
	later := now.Add(5 * time.Millisecond)
	if later.Sub(now) != 5*time.Millisecond || now.Sub(later) != -5*time.Millisecond || later.Add(-5*time.Millisecond) != now {
		t.Errorf("%v and %v", now, later)
	}
	if now.Compare(later) != -1 || later.Compare(now) != 1 || now.Compare(now) != 0 || now.Equal(later) || !now.Equal(later.Add(-5*time.Millisecond)) {
		t.Error("order")
	}
	// A wait that starts again right away ends later than the one before.
	last := now
	for range 1000 {
		n := InstantNow()
		if n.Compare(last) < 0 {
			t.Fatal("the clock goes back")
		}
		last = n
	}
	began := InstantNow()
	time.Sleep(20 * time.Millisecond)
	if d := InstantNow().Sub(began); d < 10*time.Millisecond {
		t.Errorf("%v after 20 ms", d)
	}
}

func TestInstantLimits(t *testing.T) {
	first, last := Instant{math.MinInt64}, Instant{math.MaxInt64}
	for _, tc := range []struct{ got, want any }{
		{last.Add(1), last},
		{Instant{1}.Add(math.MaxInt64), last},
		{Instant{}.Add(math.MaxInt64), last},
		{first.Add(-1), first},
		{Instant{-1}.Add(math.MinInt64), first},
		{first.Add(0), first},
		{last.Sub(first), time.Duration(math.MaxInt64)},
		{Instant{}.Sub(first), time.Duration(math.MaxInt64)},
		{first.Sub(last), time.Duration(math.MinInt64)},
		{first.Sub(Instant{1}), time.Duration(math.MinInt64)},
		{first.Sub(Instant{}), time.Duration(math.MinInt64)},
		{last.Sub(Instant{}), time.Duration(math.MaxInt64)},
		{last.Sub(last), time.Duration(0)},
		{Instant{-3}.Sub(Instant{-5}), time.Duration(2)},
	} {
		if tc.got != tc.want {
			t.Errorf("got %v, want %v", tc.got, tc.want)
		}
	}
}

func TestCountsToDuration(t *testing.T) {
	for _, tc := range []struct {
		counts, frequency int64
		want              time.Duration
	}{
		{0, 10_000_000, 0},
		{1, 10_000_000, 100},
		{25_000_001, 10_000_000, 2500*time.Millisecond + 100},
		{7, 3_000_000, 2333},
		// 100 years, where counts times a second does not fit.
		{100 * 365 * 86400 * 10_000_000, 10_000_000, 100 * 365 * 24 * time.Hour},
	} {
		if got := countsToDuration(tc.counts, tc.frequency); got != tc.want {
			t.Errorf("%d at %d: %v, want %v", tc.counts, tc.frequency, got, tc.want)
		}
	}
}
