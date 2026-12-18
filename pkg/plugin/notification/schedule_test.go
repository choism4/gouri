package notification

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func mustSchedule(t *testing.T, js string) Schedule {
	t.Helper()
	var s Schedule
	if err := json.Unmarshal([]byte(js), &s); err != nil {
		t.Fatalf("Unmarshal(%s): %v", js, err)
	}
	return s
}

func TestScheduleDecodesJavaScriptClassShapes(t *testing.T) {
	// Schedule.at(new Date(...)) serialized by JSON.stringify: undefined
	// variants are dropped, Date becomes an ISO string.
	s := mustSchedule(t, `{"at":{"date":"2030-01-02T03:04:05.000Z","repeating":false,"allowWhileIdle":false}}`)
	if s.At == nil || !s.At.Date.Equal(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("at = %+v", s.At)
	}
	s = mustSchedule(t, `{"at":null,"interval":{"interval":{"hour":9},"allowWhileIdle":false},"every":null}`)
	if s.Interval == nil || *s.Interval.Interval.Hour != 9 {
		t.Fatalf("interval = %+v", s.Interval)
	}
	s = mustSchedule(t, `{"every":{"interval":"twoWeeks","count":1,"allowWhileIdle":false}}`)
	if s.Every == nil || s.Every.Interval != EveryTwoWeeks {
		t.Fatalf("every = %+v", s.Every)
	}
	for _, bad := range []string{`{}`, `{"at":{"date":"2030-01-01T00:00:00Z"},"every":{"interval":"day","count":1}}`} {
		var s Schedule
		if err := json.Unmarshal([]byte(bad), &s); err == nil {
			t.Fatalf("Unmarshal(%s) accepted", bad)
		}
	}
}

func TestSchedulePlanAt(t *testing.T) {
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration, repeating bool) Schedule {
		return Schedule{At: &ScheduleAt{Date: now.Add(d), Repeating: repeating}}
	}
	if _, err := at(-time.Second, false).plan(now); err == nil || !strings.Contains(err.Error(), "past") {
		t.Fatalf("past date: err = %v", err)
	}
	pl, err := at(time.Hour, false).plan(now)
	if err != nil || !pl.first.Equal(now.Add(time.Hour)) || pl.next != nil {
		t.Fatalf("one-shot plan = %+v, %v", pl, err)
	}
	// Repeating repeats every (date - now), as Android's setRepeating does.
	pl, err = at(90*time.Minute, true).plan(now)
	if err != nil {
		t.Fatal(err)
	}
	next, ok := pl.next(pl.first)
	if !ok || !next.Equal(now.Add(180*time.Minute)) {
		t.Fatalf("repeat = %v %v", next, ok)
	}
}

func TestSchedulePlanEvery(t *testing.T) {
	now := time.Date(2030, 1, 31, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		unit  string
		count int
		want  time.Time
	}{
		{EverySecond, 30, now.Add(30 * time.Second)},
		{EveryMinute, 2, now.Add(2 * time.Minute)},
		{EveryHour, 1, now.Add(time.Hour)},
		{EveryDay, 3, now.AddDate(0, 0, 3)},
		{EveryWeek, 1, now.AddDate(0, 0, 7)},
		{EveryTwoWeeks, 2, now.AddDate(0, 0, 28)},
		{EveryMonth, 1, now.AddDate(0, 1, 0)},
		{EveryYear, 1, now.AddDate(1, 0, 0)},
	}
	for _, c := range cases {
		pl, err := Schedule{Every: &ScheduleEvery{Interval: c.unit, Count: c.count}}.plan(now)
		if err != nil {
			t.Fatalf("%s: %v", c.unit, err)
		}
		if !pl.first.Equal(c.want) {
			t.Fatalf("%s x%d first = %v, want %v", c.unit, c.count, pl.first, c.want)
		}
		if next, _ := pl.next(pl.first); !next.After(pl.first) {
			t.Fatalf("%s next %v not after %v", c.unit, next, pl.first)
		}
	}
	for _, bad := range []ScheduleEvery{{Interval: "fortnight", Count: 1}, {Interval: EveryDay, Count: 0}} {
		if _, err := (Schedule{Every: &bad}).plan(now); err == nil {
			t.Fatalf("every %+v accepted", bad)
		}
	}
}

func intp(v int) *int { return &v }

func TestScheduleIntervalMatchesCalendarFields(t *testing.T) {
	loc := time.FixedZone("test", 9*3600)
	now := time.Date(2030, 1, 1, 10, 30, 15, 0, loc) // a Tuesday
	cases := []struct {
		name  string
		match CalendarMatch
		want  time.Time
	}{
		{"hour 9 is tomorrow at 09:00:00", CalendarMatch{Hour: intp(9)}, time.Date(2030, 1, 2, 9, 0, 0, 0, loc)},
		{"minute 45 is this hour", CalendarMatch{Minute: intp(45)}, time.Date(2030, 1, 1, 10, 45, 0, 0, loc)},
		{"second 10 is next minute", CalendarMatch{Second: intp(10)}, time.Date(2030, 1, 1, 10, 31, 10, 0, loc)},
		{"weekday 1 is Sunday midnight", CalendarMatch{Weekday: intp(1)}, time.Date(2030, 1, 6, 0, 0, 0, 0, loc)},
		{"day 1 month 3", CalendarMatch{Month: intp(3), Day: intp(1), Hour: intp(8)}, time.Date(2030, 3, 1, 8, 0, 0, 0, loc)},
		{"leap day", CalendarMatch{Month: intp(2), Day: intp(29)}, time.Date(2032, 2, 29, 0, 0, 0, 0, loc)},
	}
	for _, c := range cases {
		pl, err := Schedule{Interval: &ScheduleInterval{Interval: c.match}}.plan(now)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !pl.first.Equal(c.want) {
			t.Fatalf("%s: first = %v, want %v", c.name, pl.first, c.want)
		}
		next, ok := pl.next(pl.first)
		if !ok || !next.After(pl.first) {
			t.Fatalf("%s: next = %v %v", c.name, next, ok)
		}
	}
	for name, m := range map[string]CalendarMatch{
		"february 30": {Month: intp(2), Day: intp(30)},
		"past year":   {Year: intp(2020)},
		"hour 24":     {Hour: intp(24)},
		"weekday 0":   {Weekday: intp(0)},
	} {
		if _, err := (Schedule{Interval: &ScheduleInterval{Interval: m}}).plan(now); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	// A year match fires once and then has no next occurrence.
	pl, err := Schedule{Interval: &ScheduleInterval{Interval: CalendarMatch{Year: intp(2031), Month: intp(6), Day: intp(1)}}}.plan(now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pl.next(pl.first); ok {
		t.Fatal("a fixed date repeats")
	}
}
