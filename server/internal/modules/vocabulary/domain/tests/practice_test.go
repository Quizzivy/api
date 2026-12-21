package domain_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/modules/vocabulary/domain"
)

func on(day string) time.Time {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return at
}

func TestADayIsTheStudentsOwn(t *testing.T) {
	late := time.Date(2026, 12, 16, 17, 30, 0, 0, time.UTC)
	for zone, want := range map[string]string{
		"":                 "2026-12-17 2026-12-16T17:00Z 2026-12-17T17:00Z monday 2026-12-14",
		"Asia/Ho_Chi_Minh": "2026-12-17 2026-12-16T17:00Z 2026-12-17T17:00Z monday 2026-12-14",
		"Nowhere/At_All":   "2026-12-17 2026-12-16T17:00Z 2026-12-17T17:00Z monday 2026-12-14",
		"Europe/London":    "2026-12-16 2026-12-16T00:00Z 2026-12-17T00:00Z monday 2026-12-14",
	} {
		day := domain.DayOf(late, zone)
		const minute = "2006-01-02T15:04Z"
		got := fmt.Sprintf("%s %s %s monday %s", day.Date.Format(time.DateOnly), day.Start.UTC().Format(minute), day.End.UTC().Format(minute), day.Monday().Format(time.DateOnly))
		if got != want {
			t.Errorf("%q: %s, want %s", zone, got, want)
		}
	}
	for day, monday := range map[string]string{"2026-12-14": "2026-12-14", "2026-12-20": "2026-12-14", "2026-12-21": "2026-12-21"} {
		if got := domain.DayOf(on(day).Add(5*time.Hour), "").Monday().Format(time.DateOnly); got != monday {
			t.Errorf("the week of %s starts on %s, want %s", day, got, monday)
		}
	}
	changed := domain.DayOf(time.Date(2026, 3, 29, 12, 0, 0, 0, time.UTC), "Europe/London")
	if got := changed.End.Sub(changed.Start); got != 23*time.Hour {
		t.Errorf("the day the clocks go forward lasts %s, want 23h", got)
	}
}

func TestTheStreakEndsTodayOrYesterday(t *testing.T) {
	today := domain.DayOf(on("2026-12-16").Add(5*time.Hour), "")
	for name, c := range map[string]struct {
		days   string
		streak int
		week   string
	}{
		"never":                {"", 0, "-------"},
		"today alone":          {"2026-12-16", 1, "--x----"},
		"up to yesterday":      {"2026-12-13 2026-12-14 2026-12-15", 3, "xx-----"},
		"today and before":     {"2026-12-14 2026-12-15 2026-12-16", 3, "xxx----"},
		"a missed day ends it": {"2026-12-12 2026-12-13 2026-12-15 2026-12-16", 2, "-xx----"},
		"two days ago is over": {"2026-12-13 2026-12-14", 0, "x------"},
	} {
		var days []time.Time
		for _, day := range strings.Fields(c.days) {
			days = append(days, on(day))
		}
		home := domain.HomeOf(today, nil, days, nil)
		week := ""
		for _, day := range home.Week {
			week += map[bool]string{true: "x", false: "-"}[day.Practised]
		}
		if home.Streak != c.streak || week != c.week {
			t.Errorf("%s: streak %d week %s, want %d %s", name, home.Streak, week, c.streak, c.week)
		}
	}
}

func TestWhatAStudentPractisesToday(t *testing.T) {
	today := domain.DayOf(on("2026-12-16").Add(5*time.Hour), "")
	list := func(id string, allowance, review, unmet, metToday int) domain.PractisedList {
		return domain.PractisedList{ID: id, Allowance: allowance, Review: review, Unmet: unmet, MetToday: metToday}
	}
	due := func(day string, count int) *domain.DueOn { return &domain.DueOn{Day: on(day), Count: count} }
	for name, c := range map[string]struct {
		lists []domain.PractisedList
		later *domain.DueOn
		want  string
	}{
		"nothing given":                  {nil, nil, "0+0, 0 min, next none"},
		"reviews and today's new words":  {[]domain.PractisedList{list("a", 10, 4, 30, 3)}, due("2026-12-17", 9), "4+7, 4 min, next none"},
		"fewer new words than allowed":   {[]domain.PractisedList{list("a", 10, 0, 2, 0)}, nil, "0+2, 1 min, next none"},
		"more met today than allowed":    {[]domain.PractisedList{list("a", 5, 1, 20, 8)}, nil, "1+0, 1 min, next none"},
		"one list in two classes":        {[]domain.PractisedList{list("a", 10, 4, 30, 0), list("a", 10, 4, 30, 0)}, nil, "4+10, 5 min, next none"},
		"two lists":                      {[]domain.PractisedList{list("a", 10, 4, 30, 0), list("b", 5, 1, 3, 0)}, nil, "5+13, 6 min, next none"},
		"done, with new words tomorrow":  {[]domain.PractisedList{list("a", 10, 0, 30, 10)}, due("2026-12-19", 4), "0+0, 0 min, next 2026-12-17: 10"},
		"done, with both tomorrow":       {[]domain.PractisedList{list("a", 10, 0, 3, 10)}, due("2026-12-17", 4), "0+0, 0 min, next 2026-12-17: 7"},
		"done, with reviews alone later": {[]domain.PractisedList{list("a", 10, 0, 0, 0)}, due("2026-12-19", 4), "0+0, 0 min, next 2026-12-19: 4"},
	} {
		home := domain.HomeOf(today, c.lists, nil, c.later)
		next := "none"
		if home.NextDue != nil {
			next = fmt.Sprintf("%s: %d", home.NextDue.Day.Format(time.DateOnly), home.NextDue.Count)
		}
		if got := fmt.Sprintf("%d+%d, %d min, next %s", home.Review, home.New, home.Minutes(), next); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
