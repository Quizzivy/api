// Package domain holds the vocabulary module's rules: word lists owned by a
// teacher, their words, and where each student stands with each word.
package domain

import (
	"errors"
	"time"
)

// Grade is how well a student remembered a card, as app.word_reviews stores it.
type Grade int

const (
	Again Grade = iota + 1
	Hard
	Good
	Easy
)

// ErrUnknownGrade refuses a grade that is none of the four.
var ErrUnknownGrade = errors.New("vocabulary: unknown grade")

// Ease is the factor a card's interval grows by, in hundredths, so that a
// schedule is exact: 250 is 2.50.
type Ease int

const (
	StartEase Ease = 250
	MinEase   Ease = 130
	MaxEase   Ease = 300
)

const (
	// AgainDelay is how long a forgotten card waits: it is shown again later in
	// the same session.
	AgainDelay = time.Minute
	// MaxIntervalDays caps every interval.
	MaxIntervalDays = 365
)

// Review is what the scheduler keeps of one student and one word. Repetitions
// counts the reviews since the card was last forgotten, so it is 0 on a card
// that was never reviewed and on the review after an Again.
type Review struct {
	Ease         Ease
	IntervalDays int
	Repetitions  int
	Lapses       int
}

// NewReview is the state of a card that was never reviewed.
func NewReview() Review { return Review{Ease: StartEase} }

// easeChange is what each grade does to a card's ease.
var easeChange = map[Grade]Ease{Again: -20, Hard: -15, Good: 0, Easy: 15}

// Next grades a card at now, and answers its new state and when it is due. It
// is an SM-2 variant without random fuzz, so the same answers always give the
// same schedule. The interval grows by the ease the card had before the grade.
func Next(card Review, grade Grade, now time.Time) (Review, time.Time, error) {
	change, known := easeChange[grade]
	if !known {
		return card, time.Time{}, ErrUnknownGrade
	}
	next := card
	next.Ease = min(max(card.Ease+change, MinEase), MaxEase)
	if grade == Again {
		next.IntervalDays, next.Repetitions = 0, 0
		next.Lapses++
		return next, now.Add(AgainDelay), nil
	}
	next.IntervalDays = intervalDays(card, grade)
	next.Repetitions++
	return next, now.Add(time.Duration(next.IntervalDays) * 24 * time.Hour), nil
}

// intervalDays is the interval of a remembered card. On a new or forgotten card
// it is the grade's first interval, which is also the least it gives later.
func intervalDays(card Review, grade Grade) int {
	least := map[Grade]int{Hard: 1, Good: 3, Easy: 7}[grade]
	if card.Repetitions == 0 {
		return least
	}
	var days int
	switch grade {
	case Hard:
		days = rounded(card.IntervalDays*120, 100)
	case Good:
		days = rounded(card.IntervalDays*int(card.Ease), 100)
	default:
		days = rounded(card.IntervalDays*int(card.Ease)*13, 1000)
	}
	return min(max(days, least), MaxIntervalDays)
}

// rounded divides two positive numbers to the nearest whole, half up.
func rounded(n, by int) int { return (2*n + by) / (2 * by) }

// Intervals is how long each grade would put a card off, for the four buttons.
type Intervals struct {
	Again, Hard, Good, Easy time.Duration
}

// Preview answers what each grade would do to card, without grading it.
func Preview(card Review) Intervals {
	days := func(grade Grade) time.Duration {
		return time.Duration(intervalDays(card, grade)) * 24 * time.Hour
	}
	return Intervals{Again: AgainDelay, Hard: days(Hard), Good: days(Good), Easy: days(Easy)}
}
