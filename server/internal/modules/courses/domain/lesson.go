package domain

import (
	"bytes"
	"slices"
	"strings"
	"time"

	"quizzivy/internal/shared/content"
)

// Kind is what a lesson is. It never changes.
type Kind string

const (
	Reading    Kind = "reading"
	Video      Kind = "video"
	Listening  Kind = "listening"
	Flashcards Kind = "flashcards"
	Test       Kind = "test"
)

// Missing is what a lesson lacks to be published, empty when it is whole.
type Missing string

const (
	MissingBody     Missing = "body"
	MissingMedia    Missing = "media"
	MissingWordList Missing = "word_list"
	MissingTest     Missing = "test"
)

var needs = map[Kind]Missing{
	Reading: MissingBody, Video: MissingMedia, Listening: MissingMedia, Flashcards: MissingWordList, Test: MissingTest,
}

// The types of file a lesson's media is, as the media library names them.
const (
	MediaVideo = "video"
	MediaAudio = "audio"
)

// The bounds of the minutes a lesson takes, and how fast a student reads.
const (
	MaxMinutes          = 240
	ReadingWordsAMinute = 200
)

// Held is a word list or a test a lesson uses, with how many words or questions
// it has. Version is a test's current one, and Unpublished a test without any,
// as a course's copy has until its teacher publishes the copied test.
type Held struct {
	ID          string
	Name        string
	Count       int
	Version     int
	Unpublished bool
}

// Lesson is one lesson of a course. Minutes is what its teacher set, 0 when the
// estimate stands. Whole is whether it holds what its kind needs. A course's
// outline carries Body only where the estimate is read from it.
type Lesson struct {
	ID        string
	Kind      Kind
	Title     string
	Status    Status
	Minutes   int
	Whole     bool
	Body      []byte
	MediaID   string
	MediaMS   int
	WordList  *Held
	Test      *Held
	Course    Ref
	Unit      Ref
	Access    Access
	UpdatedAt time.Time
}

// Missing is what the lesson lacks to be published.
func (l Lesson) Missing() Missing {
	if l.Whole {
		return ""
	}
	return needs[l.Kind]
}

// Takes is the minutes the teacher set, or the estimate, and 0 with neither.
func (l Lesson) Takes() int {
	if l.Minutes > 0 {
		return l.Minutes
	}
	return l.EstimatedMinutes()
}

// EstimatedMinutes is a reading's words at ReadingWordsAMinute, or the length of
// its file, rounded up, and 0 when there is nothing to measure.
func (l Lesson) EstimatedMinutes() int {
	var minutes int
	switch l.Kind {
	case Reading:
		body, err := content.ParseMaterial(l.Body)
		if err != nil {
			return 0
		}
		minutes = roundUp(len(strings.Fields(body.PlainText())), ReadingWordsAMinute)
	case Video, Listening:
		minutes = roundUp(l.MediaMS, int(time.Minute/time.Millisecond))
	case Flashcards, Test:
		return 0
	}
	return min(minutes, MaxMinutes)
}

func roundUp(n, unit int) int { return (n + unit - 1) / unit }

// NewLesson is the draft a teacher adds, or a ValidationError.
func NewLesson(kind Kind, title string) (Lesson, error) {
	invalid := &ValidationError{}
	clean := cleanTitle(invalid, &title)
	if _, known := needs[kind]; !known {
		invalid.AddIn("kind", "Loại bài học không hợp lệ.", "The kind of lesson is not one of the known ones.")
	}
	if err := invalid.OrNil(); err != nil {
		return Lesson{}, err
	}
	return Lesson{Kind: kind, Title: *clean, Status: Draft}, nil
}

// LessonFields is what a write gives for a lesson: a nil field is unchanged, and
// an empty Body, MediaID, WordListID or TestID, or 0 Minutes, removes it.
type LessonFields struct {
	Title      *string
	Status     *Status
	Body       *[]byte
	Minutes    *int
	MediaID    *string
	WordListID *string
	TestID     *string
	UnitID     *string
}

// LessonChange is LessonFields once they are known to be well formed. Assets are
// the files the new body shows.
type LessonChange struct {
	LessonFields
	Assets []content.AssetReference
}

// Clean reads the fields, or is a ValidationError naming each one that is not
// well formed. A body with neither text nor a file is no body.
func (f LessonFields) Clean() (LessonChange, error) {
	invalid := &ValidationError{}
	out := LessonChange{LessonFields: f}
	out.Title = cleanTitle(invalid, f.Title)
	if f.Status != nil && *f.Status != Draft && *f.Status != Published {
		invalid.AddIn("status", "Trạng thái không hợp lệ.", "The status is not one of the known ones.")
	}
	if f.Minutes != nil && (*f.Minutes < 0 || *f.Minutes > MaxMinutes) {
		invalid.AddIn("minutes", "Thời lượng phải từ 1 đến 240 phút.", "The lesson takes from 1 to 240 minutes.")
	}
	if f.Body != nil && len(*f.Body) > 0 {
		body, err := content.ParseMaterial(*f.Body)
		switch {
		case err != nil || len(body.GapIDs()) > 0:
			invalid.AddIn("body", "Nội dung bài học không hợp lệ.", "The lesson's text is not valid.")
		case strings.TrimSpace(body.PlainText()) == "" && !body.HasMedia():
			out.Body = new([]byte)
		default:
			out.Assets = body.Assets()
		}
	}
	if err := invalid.OrNil(); err != nil {
		return LessonChange{}, err
	}
	return out, nil
}

// MediaKind is the type of file a lesson of kind plays, empty when it plays none.
func (k Kind) MediaKind() string {
	switch k {
	case Video:
		return MediaVideo
	case Listening:
		return MediaAudio
	case Reading, Flashcards, Test:
	}
	return ""
}

func (k Kind) holdsText() bool { return slices.Contains([]Kind{Reading, Video, Listening}, k) }

// CheckFields is a ValidationError naming each field that a lesson of kind does
// not use.
func (c LessonChange) CheckFields(kind Kind) error {
	invalid := &ValidationError{}
	for _, field := range []struct {
		name   string
		given  bool
		usable bool
	}{
		{"body", c.Body != nil, kind.holdsText()},
		{"mediaAssetId", c.MediaID != nil, kind.MediaKind() != ""},
		{"wordListId", c.WordListID != nil, kind == Flashcards},
		{"testId", c.TestID != nil, kind == Test},
	} {
		if field.given && !field.usable {
			invalid.AddIn(field.name, "Loại bài học này không dùng trường này.", "This kind of lesson does not use this field.")
		}
	}
	if err := invalid.OrNil(); err != nil {
		return err
	}
	return nil
}

// Apply returns lesson with the change made, or an IncompleteError when it would
// be published without what its kind needs. It moves no lesson: UnitID is the
// store's to act on.
func (c LessonChange) Apply(lesson Lesson) (Lesson, error) {
	if c.Title != nil {
		lesson.Title = *c.Title
	}
	if c.Status != nil {
		lesson.Status = *c.Status
	}
	if c.Minutes != nil {
		lesson.Minutes = *c.Minutes
	}
	if c.Body != nil {
		lesson.Body = bytes.Clone(*c.Body)
	}
	if c.MediaID != nil {
		lesson.MediaID = *c.MediaID
	}
	lesson.WordList = held(lesson.WordList, c.WordListID)
	lesson.Test = held(lesson.Test, c.TestID)
	lesson.Whole = lesson.holds(needs[lesson.Kind])
	if lesson.Status == Published && !lesson.Whole {
		return Lesson{}, &IncompleteError{Missing: lesson.Missing()}
	}
	return lesson, nil
}

func held(now *Held, id *string) *Held {
	switch {
	case id == nil:
		return now
	case *id == "":
		return nil
	case now != nil && now.ID == *id:
		return now
	}
	return &Held{ID: *id}
}

func (l Lesson) holds(needed Missing) bool {
	switch needed {
	case MissingBody:
		return len(l.Body) > 0
	case MissingMedia:
		return l.MediaID != ""
	case MissingWordList:
		return l.WordList != nil
	case MissingTest:
		return l.Test != nil && !l.Test.Unpublished
	}
	return false
}
