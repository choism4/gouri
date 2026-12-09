package notification

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Schedule is the schedule of a notification, as the JavaScript Schedule class
// builds it: exactly one of At, Interval and Every is set.
type Schedule struct {
	At       *ScheduleAt       `json:"at,omitempty"`
	Interval *ScheduleInterval `json:"interval,omitempty"`
	Every    *ScheduleEvery    `json:"every,omitempty"`
}

// ScheduleAt shows the notification at Date. With Repeating it shows again
// every (Date - time of scheduling), as on Android and iOS.
type ScheduleAt struct {
	Date           time.Time `json:"date"`
	Repeating      bool      `json:"repeating"`
	AllowWhileIdle bool      `json:"allowWhileIdle"`
}

// ScheduleInterval shows the notification whenever the local time matches
// every set field of Interval (iOS UNCalendarNotificationTrigger).
type ScheduleInterval struct {
	Interval       CalendarMatch `json:"interval"`
	AllowWhileIdle bool          `json:"allowWhileIdle"`
}

// CalendarMatch holds the date components a ScheduleInterval matches. Weekday
// counts from 1 (Sunday) to 7 (Saturday), as in upstream's iOS plugin.
type CalendarMatch struct {
	Year    *int `json:"year,omitempty"`
	Month   *int `json:"month,omitempty"`
	Day     *int `json:"day,omitempty"`
	Weekday *int `json:"weekday,omitempty"`
	Hour    *int `json:"hour,omitempty"`
	Minute  *int `json:"minute,omitempty"`
	Second  *int `json:"second,omitempty"`
}

// ScheduleEvery shows the notification every Count units of Interval.
type ScheduleEvery struct {
	Interval       string `json:"interval"`
	Count          int    `json:"count"`
	AllowWhileIdle bool   `json:"allowWhileIdle"`
}

// The ScheduleEvery units of the JavaScript ScheduleEvery enum.
const (
	EveryYear     = "year"
	EveryMonth    = "month"
	EveryTwoWeeks = "twoWeeks"
	EveryWeek     = "week"
	EveryDay      = "day"
	EveryHour     = "hour"
	EveryMinute   = "minute"
	EverySecond   = "second"
)

// UnmarshalJSON accepts the shape the JavaScript class produces, where unset
// variants are undefined (dropped) or null.
func (s *Schedule) UnmarshalJSON(b []byte) error {
	var raw struct {
		At       json.RawMessage `json:"at"`
		Interval json.RawMessage `json:"interval"`
		Every    json.RawMessage `json:"every"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*s = Schedule{}
	set := 0
	if isSet(raw.At) {
		set++
		s.At = new(ScheduleAt)
		if err := json.Unmarshal(raw.At, s.At); err != nil {
			return fmt.Errorf("schedule.at: %w", err)
		}
	}
	if isSet(raw.Interval) {
		set++
		s.Interval = new(ScheduleInterval)
		if err := json.Unmarshal(raw.Interval, s.Interval); err != nil {
			return fmt.Errorf("schedule.interval: %w", err)
		}
	}
	if isSet(raw.Every) {
		set++
		s.Every = new(ScheduleEvery)
		if err := json.Unmarshal(raw.Every, s.Every); err != nil {
			return fmt.Errorf("schedule.every: %w", err)
		}
	}
	if set != 1 {
		return errors.New("schedule needs exactly one of at, interval and every")
	}
	return nil
}

func isSet(b json.RawMessage) bool {
	return len(b) > 0 && string(b) != "null"
}

// plan is a validated schedule: the first time it fires, and how to get the
// next time from the previous one (nil when it fires once).
type plan struct {
	first time.Time
	next  func(prev time.Time) (time.Time, bool)
}

// maxCalendarSearch bounds the search for a calendar match, so a match that
// never happens (February 30th) is rejected instead of searched forever.
const maxCalendarSearch = 8 * 366 * 24 * time.Hour

func (s Schedule) plan(now time.Time) (plan, error) {
	switch {
	case s.At != nil:
		at := s.At.Date
		if !at.After(now) {
			return plan{}, errors.New("scheduled time is in the past")
		}
		if !s.At.Repeating {
			return plan{first: at}, nil
		}
		period := at.Sub(now)
		if period < time.Second {
			return plan{}, errors.New("repeating schedule interval is shorter than a second")
		}
		return plan{first: at, next: func(prev time.Time) (time.Time, bool) { return prev.Add(period), true }}, nil
	case s.Every != nil:
		step, err := everyStep(s.Every.Interval, s.Every.Count)
		if err != nil {
			return plan{}, err
		}
		first := step(now)
		if first.Sub(now) < time.Second {
			return plan{}, errors.New("repeating schedule interval is shorter than a second")
		}
		return plan{first: first, next: func(prev time.Time) (time.Time, bool) { return step(prev), true }}, nil
	case s.Interval != nil:
		m := s.Interval.Interval
		if err := m.validate(); err != nil {
			return plan{}, err
		}
		first, ok := m.next(now)
		if !ok {
			return plan{}, errors.New("schedule interval never matches a future date")
		}
		return plan{first: first, next: m.next}, nil
	}
	return plan{}, errors.New("schedule needs exactly one of at, interval and every")
}

func everyStep(unit string, count int) (func(time.Time) time.Time, error) {
	if count < 1 {
		return nil, fmt.Errorf("schedule every count must be at least 1, got %d", count)
	}
	var d time.Duration
	switch unit {
	case EveryYear:
		return func(t time.Time) time.Time { return t.AddDate(count, 0, 0) }, nil
	case EveryMonth:
		return func(t time.Time) time.Time { return t.AddDate(0, count, 0) }, nil
	case EveryTwoWeeks:
		return func(t time.Time) time.Time { return t.AddDate(0, 0, 14*count) }, nil
	case EveryWeek:
		return func(t time.Time) time.Time { return t.AddDate(0, 0, 7*count) }, nil
	case EveryDay:
		return func(t time.Time) time.Time { return t.AddDate(0, 0, count) }, nil
	case EveryHour:
		d = time.Hour
	case EveryMinute:
		d = time.Minute
	case EverySecond:
		d = time.Second
	default:
		return nil, fmt.Errorf("unknown schedule every interval %q", unit)
	}
	step := time.Duration(count) * d
	return func(t time.Time) time.Time { return t.Add(step) }, nil
}

func (m CalendarMatch) validate() error {
	check := func(name string, v *int, lo, hi int) error {
		if v != nil && (*v < lo || *v > hi) {
			return fmt.Errorf("schedule interval %s %d is out of range %d..%d", name, *v, lo, hi)
		}
		return nil
	}
	return errors.Join(
		check("month", m.Month, 1, 12),
		check("day", m.Day, 1, 31),
		check("weekday", m.Weekday, 1, 7),
		check("hour", m.Hour, 0, 23),
		check("minute", m.Minute, 0, 59),
		check("second", m.Second, 0, 59),
	)
}

func (m CalendarMatch) matchesDay(t time.Time) bool {
	return (m.Year == nil || t.Year() == *m.Year) &&
		(m.Month == nil || int(t.Month()) == *m.Month) &&
		(m.Day == nil || t.Day() == *m.Day) &&
		(m.Weekday == nil || int(t.Weekday())+1 == *m.Weekday)
}

// next returns the first local time after `after` matching every set field.
// Unset fields smaller than the largest set one count as zero (a match on
// hour 9 fires at 09:00:00), as calendar triggers do.
func (m CalendarMatch) next(after time.Time) (time.Time, bool) {
	loc := after.Location()
	after = after.Truncate(time.Second)
	limit := after.Add(maxCalendarSearch)
	day := time.Date(after.Year(), after.Month(), after.Day(), 0, 0, 0, 0, loc)
	for ; !day.After(limit); day = day.AddDate(0, 0, 1) {
		if m.Year != nil && day.Year() > *m.Year {
			return time.Time{}, false
		}
		if !m.matchesDay(day) {
			continue
		}
		if t, ok := m.firstTimeOn(day, after); ok {
			return t, true
		}
	}
	return time.Time{}, false
}

func (m CalendarMatch) firstTimeOn(day, after time.Time) (time.Time, bool) {
	hours, minutes, seconds := span(m.Hour, 0, 23), span(m.Minute, 0, 59), span(m.Second, 0, 59)
	// Fields below the largest set one default to zero instead of every value.
	if m.Second == nil && (m.Minute != nil || m.Hour != nil) {
		seconds = []int{0}
	}
	if m.Minute == nil && m.Hour != nil {
		minutes = []int{0}
	}
	if m.Hour == nil && m.Minute == nil && m.Second == nil {
		hours, minutes, seconds = []int{0}, []int{0}, []int{0}
	}
	for _, h := range hours {
		for _, mi := range minutes {
			for _, s := range seconds {
				t := time.Date(day.Year(), day.Month(), day.Day(), h, mi, s, 0, day.Location())
				// A DST gap moves the time; it no longer matches the fields.
				if t.Hour() != h || t.Minute() != mi || t.Day() != day.Day() {
					continue
				}
				if t.After(after) {
					return t, true
				}
			}
		}
	}
	return time.Time{}, false
}

func span(v *int, lo, hi int) []int {
	if v != nil {
		return []int{*v}
	}
	out := make([]int, 0, hi-lo+1)
	for i := lo; i <= hi; i++ {
		out = append(out, i)
	}
	return out
}
