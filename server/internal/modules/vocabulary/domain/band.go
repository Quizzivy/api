package domain

// Band is how a word is going with the students practising it.
type Band string

const (
	BandNotStarted Band = "not_started"
	BandLearning   Band = "learning"
	BandHard       Band = "hard"
	BandMastered   Band = "mastered"
)

// A word is mastered once this percentage of the students know it, and hard
// only once this many have graded it, so that one bad day names no word hard.
const (
	masteredPercent  = 70
	hardMinimumGrade = 3
)

// WordTally counts the students practising a word: all of them, those who have
// graded it, those who know it, those whose last grade was Again or Hard, and
// those for whom it was Again.
type WordTally struct {
	Students   int
	Graded     int
	Known      int
	Struggling int
	Forgotten  int
}

// Band tests the four in one order, so that no word is in two.
func (t WordTally) Band() Band {
	switch {
	case t.Graded == 0:
		return BandNotStarted
	case t.Known*100 >= masteredPercent*t.Students:
		return BandMastered
	case t.Graded >= hardMinimumGrade && t.Struggling*2 >= t.Graded:
		return BandHard
	}
	return BandLearning
}

// KnownPercent is how many of the students know the word, rounded down so that
// a word reads 70% only once it is mastered.
func (t WordTally) KnownPercent() int {
	if t.Students == 0 {
		return 0
	}
	return t.Known * 100 / t.Students
}
