package domain

import "time"

// KnownIntervalDays is the least interval of a word a student knows; a word
// whose last grade was Again is not known, whatever its interval.
const KnownIntervalDays = 7

// DefaultZone is the zone a student's days are read in when their profile names
// none.
const DefaultZone = "Asia/Ho_Chi_Minh"

// ListStats is how a list is going with the students practising it. Words and
// the counts of Bands cover the whole list.
type ListStats struct {
	Assigned   int
	Practising int
	Words      int
	Bands      map[Band]int
	// KnownPercent is the average share of the list a student knows, nil when
	// there is no student or no word.
	KnownPercent *int
	// Hardest is the word most of them last graded Again, the first in the
	// list's order when several tie, and nil when there is none.
	Hardest *HardWord
}

// HardWord is a word and how many students last graded it Again.
type HardWord struct {
	ID          string
	Term        string
	ForgottenBy int
}

// TalliedWord is a word of a list with how it is going.
type TalliedWord struct {
	ID   string
	Term string
	WordTally
}

// StatsOf sums every word of a list, in its order, practised by assigned
// students, practising of whom have graded one.
func StatsOf(words []TalliedWord, assigned, practising int) ListStats {
	stats := ListStats{Assigned: assigned, Practising: practising, Words: len(words), Bands: map[Band]int{}}
	known, forgotten := 0, 0
	for _, word := range words {
		stats.Bands[word.Band()]++
		known += word.Known
		if word.Forgotten > forgotten {
			forgotten = word.Forgotten
			stats.Hardest = &HardWord{ID: word.ID, Term: word.Term, ForgottenBy: forgotten}
		}
	}
	stats.KnownPercent = AverageKnown(known, assigned, len(words))
	return stats
}

// AverageKnown is the average share of words words that students students know,
// known counting every word of every student, rounded down; nil when there is
// no student or no word.
func AverageKnown(known, students, words int) *int {
	if students == 0 || words == 0 {
		return nil
	}
	percent := known * 100 / (students * words)
	return &percent
}

// ClassProgress is a class that has a list, with its settings and how its
// students are doing.
type ClassProgress struct {
	Class             Use
	Archived          bool
	NewWordsPerDay    int
	DailyReminder     bool
	Students          int
	PractisedThisWeek int
	KnownPercent      *int
}

// StudentProgress is how one student stands with a list. LastPractisedOn is
// their last day with a graded word of any list, nil when there is none.
type StudentProgress struct {
	Student           Use
	WordsMet          int
	WordsKnown        int
	LastPractisedOn   *time.Time
	PractisedThisWeek bool
}
