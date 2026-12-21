package domain_test

import (
	"errors"
	"strings"
	"testing"

	"quizzivy/internal/modules/courses/domain"
)

func reading(words int) []byte {
	return []byte(`{"format":"semantic_v1","blocks":[{"type":"paragraph","content":[{"type":"text","text":"` +
		strings.TrimSpace(strings.Repeat("word ", words)) + `","marks":[]}]}]}`)
}

func outline(units ...string) []domain.UnitOrder {
	var out []domain.UnitOrder
	for _, unit := range units {
		names := strings.Fields(unit)
		out = append(out, domain.UnitOrder{ID: names[0], LessonIDs: names[1:]})
	}
	return out
}

func TestAnOutlineNamesEveryUnitAndLessonOnce(t *testing.T) {
	held := outline("u1 a b", "u2 c", "u3")
	for name, c := range map[string]struct {
		wanted []domain.UnitOrder
		fits   bool
	}{
		"the same":                        {outline("u1 a b", "u2 c", "u3"), true},
		"units and lessons moved":         {outline("u3 c b", "u2", "u1 a"), true},
		"a lesson left out":               {outline("u1 a", "u2 c", "u3"), false},
		"a unit left out":                 {outline("u1 a b", "u2 c"), false},
		"a lesson twice":                  {outline("u1 a b a", "u2 c", "u3"), false},
		"a lesson twice, another gone":    {outline("u1 a a", "u2 c", "u3"), false},
		"a unit twice":                    {outline("u1 a b", "u2 c", "u3", "u3"), false},
		"a lesson of another course":      {outline("u1 a b", "u2 c x", "u3"), false},
		"a lesson's id in a unit's place": {outline("a u1 b", "u2 c", "u3"), false},
		"nothing":                         {nil, false},
	} {
		if err := domain.CheckOutline(held, c.wanted); (err == nil) != c.fits || (err != nil && !errors.Is(err, domain.ErrOutlineMismatch)) {
			t.Errorf("%s: %v, want fits = %v", name, err, c.fits)
		}
	}
	if !domain.SameOrder(held, outline("u1 a b", "u2 c", "u3")) || domain.SameOrder(held, outline("u1 b a", "u2 c", "u3")) {
		t.Error("only the outline in the same order is the same order")
	}
}

func TestTheMinutesOfALessonAreEstimatedFromWhatItHolds(t *testing.T) {
	for name, c := range map[string]struct {
		lesson domain.Lesson
		want   int
	}{
		"one word":               {domain.Lesson{Kind: domain.Reading, Body: reading(1)}, 1},
		"200 words":              {domain.Lesson{Kind: domain.Reading, Body: reading(200)}, 1},
		"201 words":              {domain.Lesson{Kind: domain.Reading, Body: reading(201)}, 2},
		"nothing to read":        {domain.Lesson{Kind: domain.Reading}, 0},
		"a minute of video":      {domain.Lesson{Kind: domain.Video, MediaID: "m", MediaMS: 60_000}, 1},
		"a little over":          {domain.Lesson{Kind: domain.Listening, MediaID: "m", MediaMS: 60_001}, 2},
		"a file not measured":    {domain.Lesson{Kind: domain.Video, MediaID: "m"}, 0},
		"a video, not its notes": {domain.Lesson{Kind: domain.Video, Body: reading(900), MediaID: "m", MediaMS: 30_000}, 1},
		"very long":              {domain.Lesson{Kind: domain.Listening, MediaID: "m", MediaMS: 300 * 60_000}, domain.MaxMinutes},
		"a test":                 {domain.Lesson{Kind: domain.Test, Test: &domain.Held{ID: "t", Count: 20}}, 0},
	} {
		if got := c.lesson.EstimatedMinutes(); got != c.want {
			t.Errorf("%s: %d minutes, want %d", name, got, c.want)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestALessonIsPublishedOnlyWithWhatItsKindNeeds(t *testing.T) {
	publish := domain.LessonFields{Status: ptr(domain.Published)}
	for _, c := range []struct {
		kind    domain.Kind
		missing domain.Missing
		give    func(*domain.LessonFields)
	}{
		{domain.Reading, domain.MissingBody, func(f *domain.LessonFields) { f.Body = ptr(reading(3)) }},
		{domain.Video, domain.MissingMedia, func(f *domain.LessonFields) { f.MediaID = ptr("file") }},
		{domain.Listening, domain.MissingMedia, func(f *domain.LessonFields) { f.MediaID = ptr("file") }},
		{domain.Flashcards, domain.MissingWordList, func(f *domain.LessonFields) { f.WordListID = ptr("list") }},
		{domain.Test, domain.MissingTest, func(f *domain.LessonFields) { f.TestID = ptr("test") }},
	} {
		draft, err := domain.NewLesson(c.kind, "  Bài 1 ")
		if err != nil || draft.Title != "Bài 1" || draft.Status != domain.Draft || draft.Missing() != c.missing {
			t.Fatalf("a new %s lesson is %+v (%v), want a draft that lacks its %s", c.kind, draft, err, c.missing)
		}
		change := func(fields domain.LessonFields) (domain.Lesson, error) {
			cleaned, err := fields.Clean()
			if err != nil {
				t.Fatal(err)
			}
			if err := cleaned.CheckFields(c.kind); err != nil {
				t.Fatalf("%s: %v", c.kind, err)
			}
			return cleaned.Apply(draft)
		}
		var incomplete *domain.IncompleteError
		if _, err := change(publish); !errors.As(err, &incomplete) || incomplete.Missing != c.missing {
			t.Errorf("publishing an empty %s lesson: %v, want a refusal naming its %s", c.kind, err, c.missing)
		}
		whole := publish
		c.give(&whole)
		lesson, err := change(whole)
		if err != nil || lesson.Status != domain.Published || lesson.Missing() != "" {
			t.Errorf("publishing a whole %s lesson: %+v, %v", c.kind, lesson, err)
		}
	}
}

func TestAPublishedLessonCannotLoseWhatItNeeds(t *testing.T) {
	lesson := domain.Lesson{Kind: domain.Reading, Title: "Bài", Status: domain.Published, Whole: true, Body: reading(2)}
	for name, body := range map[string][]byte{
		"no body":    nil,
		"blank text": []byte(`{"format":"semantic_v1","blocks":[{"type":"paragraph","content":[{"type":"text","text":"  ","marks":[]}]}]}`),
	} {
		change, err := domain.LessonFields{Body: &body}.Clean()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if _, err := change.Apply(lesson); err == nil {
			t.Errorf("%s: the published lesson lost its text", name)
		}
		change.Status = ptr(domain.Draft)
		if drafted, err := change.Apply(lesson); err != nil || drafted.Missing() != domain.MissingBody {
			t.Errorf("%s, returned to draft at once: %+v, %v", name, drafted, err)
		}
	}
}

func TestALessonTakesOnlyTheFieldsOfItsKind(t *testing.T) {
	empty := ""
	fields := map[string]domain.LessonFields{
		"body": {Body: ptr([]byte(nil))}, "mediaAssetId": {MediaID: &empty}, "wordListId": {WordListID: &empty}, "testId": {TestID: &empty},
	}
	for kind, takes := range map[domain.Kind]string{
		domain.Reading: "body", domain.Video: "body mediaAssetId", domain.Listening: "body mediaAssetId", domain.Flashcards: "wordListId", domain.Test: "testId",
	} {
		for name, given := range fields {
			change, err := given.Clean()
			if err != nil {
				t.Fatal(err)
			}
			if taken := change.CheckFields(kind) == nil; taken != strings.Contains(takes, name) {
				t.Errorf("a %s lesson given %s: taken = %v", kind, name, taken)
			}
		}
	}
}

func TestFieldsOutsideTheirBoundsAreRefused(t *testing.T) {
	long := strings.Repeat("ă", domain.MaxTitle)
	if _, err := (domain.CourseFields{Title: &long, Level: ptr("b1"), Description: ptr("")}).Clean(); err != nil {
		t.Errorf("a title of exactly %d letters: %v", domain.MaxTitle, err)
	}
	for name, err := range map[string]error{
		"a blank title":              second(domain.CourseFields{Title: ptr(" \u200b ")}.Clean()),
		"a title too long":           second(domain.CourseFields{Title: ptr(long + "a")}.Clean()),
		"an unknown level":           second(domain.CourseFields{Level: ptr("d1")}.Clean()),
		"a description too long":     second(domain.CourseFields{Description: ptr(strings.Repeat("a", domain.MaxDescription+1))}.Clean()),
		"an unknown kind":            second(domain.NewLesson("quiz", "Bài")),
		"an unknown status":          second(domain.LessonFields{Status: ptr(domain.Status("hidden"))}.Clean()),
		"241 minutes":                second(domain.LessonFields{Minutes: ptr(241)}.Clean()),
		"a body that is no document": second(domain.LessonFields{Body: ptr([]byte(`{"format":"html"}`))}.Clean()),
		"a unit with no rule":        second(domain.UnitFields{Title: ptr("Chương 1")}.Apply(domain.Unit{})),
		"a date with no rule for it": second(domain.UnitFields{Title: ptr("Chương 1"), Rule: ptr(domain.ReleaseOpen), ReleaseOn: ptr(on(4))}.Apply(domain.Unit{})),
		"a dated unit with no date":  second(domain.UnitFields{Title: ptr("Chương 1"), Rule: ptr(domain.ReleaseOnDate)}.Apply(domain.Unit{})),
	} {
		var invalid *domain.ValidationError
		if !errors.As(err, &invalid) {
			t.Errorf("%s: %v, want a refusal naming the field", name, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }

func TestAUnitThatNoLongerOpensOnADateForgetsIt(t *testing.T) {
	dated := domain.Unit{Title: "Chương 1", Rule: domain.ReleaseOnDate, ReleaseOn: on(4)}
	if unit, err := (domain.UnitFields{Title: ptr("Chương một")}).Apply(dated); err != nil || unit.ReleaseOn != on(4) || unit.Title != "Chương một" {
		t.Errorf("renaming it: %+v, %v", unit, err)
	}
	if unit, err := (domain.UnitFields{Rule: ptr(domain.ReleaseAfterPrevious)}).Apply(dated); err != nil || unit.ReleaseOn != (domain.Date{}) {
		t.Errorf("opening it after the one before: %+v, %v", unit, err)
	}
}

func TestPublishingACourseTakesItsWholeDraftsOnlyWhenAsked(t *testing.T) {
	course := domain.Course{Units: []domain.Unit{{Lessons: []domain.Lesson{
		{ID: "whole", Status: domain.Draft, Whole: true}, {ID: "empty", Status: domain.Draft},
	}}}}
	if drafts, err := course.ToPublish(true); err != nil || len(drafts) != 1 || drafts[0].ID != "whole" {
		t.Errorf("with its drafts: %+v, %v", drafts, err)
	}
	if _, err := course.ToPublish(false); !errors.Is(err, domain.ErrNoLesson) {
		t.Errorf("without them: %v, want ErrNoLesson", err)
	}
	course.Units[0].Lessons[1].Status = domain.Published
	if drafts, err := course.ToPublish(false); err != nil || len(drafts) != 0 {
		t.Errorf("with a lesson published already: %+v, %v", drafts, err)
	}
}

func TestCompletionIsAWholePercentOfEveryLessonOfEveryStudent(t *testing.T) {
	for _, c := range []struct{ done, students, lessons, want int }{{0, 2, 3, 0}, {3, 2, 3, 50}, {2, 1, 3, 67}, {6, 2, 3, 100}} {
		if got := domain.Completion(c.done, c.students, c.lessons); got == nil || *got != c.want {
			t.Errorf("%d done by %d students of %d lessons: %v, want %d", c.done, c.students, c.lessons, got, c.want)
		}
	}
	if domain.Completion(0, 0, 3) != nil || domain.Completion(0, 2, 0) != nil {
		t.Error("a course with no student or no lesson has an average")
	}
}
