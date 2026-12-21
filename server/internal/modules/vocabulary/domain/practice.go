package domain

import (
	"cmp"
	"time"
)

const (
	// MaxSessionCards is how many cards one session holds.
	MaxSessionCards = 50
	// ReminderHour is the hour of a student's own day from which they are
	// reminded to practise.
	ReminderHour   = 19
	secondsPerCard = 20
)

// ClassSettings is how a class practises a list. A nil field of a change is
// left as it is.
type ClassSettings struct {
	NewWordsPerDay *int
	DailyReminder  *bool
}

// Day is a student's calendar day: Date is it at midnight UTC, as a date column
// reads, and Start and End bound it in time.
type Day struct {
	Date  time.Time
	Start time.Time
	End   time.Time
	zone  *time.Location
}

// DayOf is the day now falls on in zone, or in DefaultZone when zone names
// none.
func DayOf(now time.Time, zone string) Day {
	location, err := time.LoadLocation(cmp.Or(zone, DefaultZone))
	if err != nil {
		location = time.FixedZone(DefaultZone, 7*60*60)
	}
	local := now.In(location)
	year, month, day := local.Date()
	return Day{
		Date: time.Date(year, month, day, 0, 0, 0, 0, time.UTC), zone: location,
		Start: time.Date(year, month, day, 0, 0, 0, 0, location), End: time.Date(year, month, day+1, 0, 0, 0, 0, location),
	}
}

// Evening is when the day's reminder to practise falls due.
func (d Day) Evening() time.Time {
	year, month, day := d.Date.Date()
	return time.Date(year, month, day, ReminderHour, 0, 0, 0, d.zone)
}

// Zone is the name of the zone d is read in.
func (d Day) Zone() string { return d.zone.String() }

// Monday is the first day of the week d is in.
func (d Day) Monday() time.Time { return d.Date.AddDate(0, 0, -((int(d.Date.Weekday()) + 6) % 7)) }

// PractisedList is a list as one student stands with it, in one of their
// classes. Allowance is the larger one when several classes have the list, so
// its figures are the same in each.
type PractisedList struct {
	ID        string
	Name      string
	Class     Use
	Allowance int
	// Reminder is whether this class has the daily reminder on for the list.
	Reminder bool
	Words    int
	Known    int
	// Review counts the words met before that are due today; Unmet those never
	// graded, and MetToday those graded for the first time today.
	Review   int
	Unmet    int
	MetToday int
}

// New is what is left of today's new words.
func (l PractisedList) New() int { return min(l.Unmet, max(l.Allowance-l.MetToday, 0)) }

// Due is today's words, met and new together.
func (l PractisedList) Due() int { return l.Review + l.New() }

// DueOn is a day with words due, and how many.
type DueOn struct {
	Day   time.Time
	Count int
}

// PracticeDay is a day of the week and whether the student graded a word on it.
type PracticeDay struct {
	Day       time.Time
	Practised bool
}

// PracticeHome is what a student has to practise today.
type PracticeHome struct {
	Review  int
	New     int
	NextDue *DueOn
	Lists   []PractisedList
	Streak  int
	Week    []PracticeDay
}

// Total is today's words, met and new together.
func (h PracticeHome) Total() int { return h.Review + h.New }

// Minutes is about how long today's words take, rounded up.
func (h PracticeHome) Minutes() int { return (h.Total()*secondsPerCard + 59) / 60 }

// HomeOf adds up a student's lists on today. practised holds every day with a
// graded word. later is the first day after today with a word due for review,
// nil when there is none.
func HomeOf(today Day, lists []PractisedList, practised []time.Time, later *DueOn) PracticeHome {
	days := make(map[time.Time]bool, len(practised))
	for _, day := range practised {
		days[day.UTC()] = true
	}
	home := PracticeHome{Lists: lists, Streak: streak(today.Date, days), NextDue: later}
	newTomorrow := 0
	counted := map[string]bool{}
	for _, list := range lists {
		if counted[list.ID] {
			continue
		}
		counted[list.ID] = true
		home.Review += list.Review
		home.New += list.New()
		newTomorrow += min(list.Unmet, list.Allowance)
	}
	switch tomorrow := today.Date.AddDate(0, 0, 1); {
	case home.Total() > 0:
		home.NextDue = nil
	case newTomorrow > 0 && later != nil && later.Day.Equal(tomorrow):
		home.NextDue = &DueOn{Day: tomorrow, Count: newTomorrow + later.Count}
	case newTomorrow > 0:
		home.NextDue = &DueOn{Day: tomorrow, Count: newTomorrow}
	}
	for i := range 7 {
		day := today.Monday().AddDate(0, 0, i)
		home.Week = append(home.Week, PracticeDay{Day: day, Practised: days[day]})
	}
	return home
}

func streak(today time.Time, practised map[time.Time]bool) int {
	day := today
	if !practised[day] {
		day = day.AddDate(0, 0, -1)
	}
	run := 0
	for ; practised[day]; day = day.AddDate(0, 0, -1) {
		run++
	}
	return run
}

// ToRemind is how many words to remind a student of on today: all of today's,
// or 0 when they have graded a word today or when no class has the reminder on
// for a list with words due.
func (h PracticeHome) ToRemind(today Day) int {
	for _, day := range h.Week {
		if day.Practised && day.Day.Equal(today.Date) {
			return 0
		}
	}
	for _, list := range h.Lists {
		if list.Reminder && list.Due() > 0 {
			return h.Total()
		}
	}
	return 0
}

// Card is a word of a session. Review is the state its next grade starts from,
// NewReview when IsNew.
type Card struct {
	Word
	IsNew  bool
	Review Review
}

// Session is the cards to practise now, and how many more there are.
type Session struct {
	Cards     []Card
	Remaining int
}

// Graded is a student's grade of a word. ReviewID is the client's, one for each
// grade, so that a grade sent twice counts once. LessonID is the flashcards
// lesson it was given in, empty outside one.
type Graded struct {
	StudentID string
	WordID    string
	ReviewID  string
	LessonID  string
	Grade     Grade
	Now       time.Time
}

// Scheduled is when a graded word comes back.
type Scheduled struct {
	DueAt        time.Time
	IntervalDays int
	Known        bool
}

// IsKnown tells whether a student knows a word whose last grade was grade.
func IsKnown(intervalDays int, grade Grade) bool {
	return intervalDays >= KnownIntervalDays && grade != Again
}
