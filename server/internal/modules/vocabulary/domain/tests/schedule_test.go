package domain_test

import (
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"quizzivy/internal/modules/vocabulary/domain"
)

var now = time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)

const day = 24 * time.Hour

func TestACardIsPutOffByItsGrade(t *testing.T) {
	fresh := domain.NewReview()
	forgotten := domain.Review{Ease: 230, IntervalDays: 0, Repetitions: 0, Lapses: 1}
	known := domain.Review{Ease: 250, IntervalDays: 10, Repetitions: 3}
	for name, c := range map[string]struct {
		card  domain.Review
		grade domain.Grade
		want  domain.Review
		in    time.Duration
	}{
		"new, again": {fresh, domain.Again, domain.Review{Ease: 230, Lapses: 1}, time.Minute},
		"new, hard":  {fresh, domain.Hard, domain.Review{Ease: 235, IntervalDays: 1, Repetitions: 1}, day},
		"new, good":  {fresh, domain.Good, domain.Review{Ease: 250, IntervalDays: 3, Repetitions: 1}, 3 * day},
		"new, easy":  {fresh, domain.Easy, domain.Review{Ease: 265, IntervalDays: 7, Repetitions: 1}, 7 * day},

		"after an again, good": {forgotten, domain.Good, domain.Review{Ease: 230, IntervalDays: 3, Repetitions: 1, Lapses: 1}, 3 * day},

		"known, again": {known, domain.Again, domain.Review{Ease: 230, Lapses: 1}, time.Minute},
		"known, hard":  {known, domain.Hard, domain.Review{Ease: 235, IntervalDays: 12, Repetitions: 4}, 12 * day},
		"known, good":  {known, domain.Good, domain.Review{Ease: 250, IntervalDays: 25, Repetitions: 4}, 25 * day},
		// 10 × 2.50 × 1.3 = 32.5, rounded half up.
		"known, easy": {known, domain.Easy, domain.Review{Ease: 265, IntervalDays: 33, Repetitions: 4}, 33 * day},

		"the least an interval is": {domain.Review{Ease: 130, IntervalDays: 1, Repetitions: 1}, domain.Good,
			domain.Review{Ease: 130, IntervalDays: 3, Repetitions: 2}, 3 * day},
		"the least ease": {domain.Review{Ease: 140, IntervalDays: 10, Repetitions: 1}, domain.Again,
			domain.Review{Ease: 130, Lapses: 1}, time.Minute},
		"the most ease": {domain.Review{Ease: 295, IntervalDays: 10, Repetitions: 1}, domain.Easy,
			domain.Review{Ease: 300, IntervalDays: 38, Repetitions: 2}, 38 * day},
		"a year at most": {domain.Review{Ease: 250, IntervalDays: 200, Repetitions: 5}, domain.Good,
			domain.Review{Ease: 250, IntervalDays: 365, Repetitions: 6}, 365 * day},
	} {
		got, due, err := domain.Next(c.card, c.grade, now)
		if err != nil || got != c.want || !due.Equal(now.Add(c.in)) {
			t.Errorf("%s: %+v due in %v (%v), want %+v in %v", name, got, due.Sub(now), err, c.want, c.in)
		}
	}
}

func TestAnUnknownGradeChangesNothing(t *testing.T) {
	card := domain.NewReview()
	for _, grade := range []domain.Grade{0, 5, -1} {
		if got, _, err := domain.Next(card, grade, now); !errors.Is(err, domain.ErrUnknownGrade) || got != card {
			t.Errorf("grade %d: %+v, %v", grade, got, err)
		}
	}
}

// TestTheButtonsSayWhatTheGradesDo walks many cards through random grades. At
// each step the four previews are what Next then does, they never shrink from
// one grade to a better one, and the state stays where app.word_reviews (00186)
// lets it be.
func TestTheButtonsSayWhatTheGradesDo(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		card := domain.NewReview()
		for range 40 {
			shown := domain.Preview(card)
			if shown.Again >= shown.Hard || shown.Hard > shown.Good || shown.Good > shown.Easy {
				t.Fatalf("%+v shows %+v, want each grade to put it off at least as long as the one below", card, shown)
			}
			for grade, want := range map[domain.Grade]time.Duration{
				domain.Again: shown.Again, domain.Hard: shown.Hard, domain.Good: shown.Good, domain.Easy: shown.Easy,
			} {
				if _, due, err := domain.Next(card, grade, now); err != nil || due.Sub(now) != want {
					t.Fatalf("%+v graded %d is due in %v (%v), and its button said %v", card, grade, due.Sub(now), err, want)
				}
			}
			card, _, _ = domain.Next(card, domain.Grade(1+random.IntN(4)), now)
			if card.Ease < 130 || card.Ease > 300 || card.IntervalDays < 0 || card.IntervalDays > 365 || card.Repetitions < 0 || card.Lapses < 0 {
				t.Fatalf("%+v is outside what the table holds", card)
			}
		}
	}
}
