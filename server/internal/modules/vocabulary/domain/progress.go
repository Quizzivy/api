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
}

// StatsOf sums the tallies of every word of a list practised by assigned
// students, practising of whom have graded one.
func StatsOf(tallies []WordTally, assigned, practising int) ListStats {
	stats := ListStats{Assigned: assigned, Practising: practising, Words: len(tallies), Bands: map[Band]int{}}
	known := 0
	for _, tally := range tallies {
		stats.Bands[tally.Band()]++
		known += tally.Known
	}
	stats.KnownPercent = AverageKnown(known, assigned, len(tallies))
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
