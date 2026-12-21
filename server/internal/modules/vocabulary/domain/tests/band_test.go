package domain_test

import (
	"testing"

	"quizzivy/internal/modules/vocabulary/domain"
)

func TestTheBandOfAWord(t *testing.T) {
	for _, c := range []struct {
		students, graded, known, struggling int
		want                                domain.Band
		percent                             int
	}{
		{0, 0, 0, 0, domain.BandNotStarted, 0},
		{10, 0, 0, 0, domain.BandNotStarted, 0},
		{10, 1, 0, 1, domain.BandLearning, 0},
		{10, 2, 0, 2, domain.BandLearning, 0},
		{10, 3, 0, 1, domain.BandLearning, 0},
		{10, 3, 0, 2, domain.BandHard, 0},
		{10, 4, 2, 2, domain.BandHard, 20},
		{10, 10, 6, 4, domain.BandLearning, 60},
		{10, 10, 7, 5, domain.BandMastered, 70},
		{23, 23, 16, 0, domain.BandLearning, 69},
		{1, 1, 1, 0, domain.BandMastered, 100},
	} {
		tally := domain.WordTally{Students: c.students, Graded: c.graded, Known: c.known, Struggling: c.struggling}
		if tally.Band() != c.want || tally.KnownPercent() != c.percent {
			t.Errorf("%+v is %s at %d%%, want %s at %d%%", tally, tally.Band(), tally.KnownPercent(), c.want, c.percent)
		}
	}
}
