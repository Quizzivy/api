package http_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/vocabulary/application"
	"quizzivy/internal/modules/vocabulary/domain"
	vocabularyhttp "quizzivy/internal/modules/vocabulary/http"
	"quizzivy/internal/shared/access"
)

type practice struct {
	store
	home     domain.PracticeHome
	session  domain.Session
	graded   domain.Graded
	settings domain.ClassSettings
}

func (p *practice) Home(_ context.Context, _ string, _ time.Time) (domain.PracticeHome, error) {
	return p.home, nil
}

func (p *practice) Session(context.Context, string, string, time.Time) (domain.Session, error) {
	return p.session, nil
}

func (p *practice) Review(_ context.Context, grade domain.Graded, _ string) (domain.Scheduled, error) {
	p.graded = grade
	return domain.Scheduled{DueAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), IntervalDays: 3}, nil
}

func (p *practice) UpdateClass(_ context.Context, _ domain.Write, _, class string, settings domain.ClassSettings) (domain.ClassProgress, error) {
	p.settings = settings
	half := 50
	return domain.ClassProgress{Class: domain.Use{ID: class, Name: "Lớp A"}, NewWordsPerDay: 15, Students: 4, KnownPercent: &half}, nil
}

func servingPractice(p *practice) vocabularyhttp.Vocabulary {
	return vocabularyhttp.NewVocabulary(application.New(p), nil)
}

func containsAll(text string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(text, part) {
			return false
		}
	}
	return true
}

func TestTheHomeIsWrittenAsTheContractHasIt(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	list, class := uuid.NewString(), uuid.NewString()
	s := &practice{home: domain.PracticeHome{
		Review: 4, New: 3, NextDue: &domain.DueOn{Day: day(19), Count: 2}, Streak: 2,
		Lists: []domain.PractisedList{{ID: list, Name: "Animals", Class: domain.Use{ID: class, Name: "Lớp A"}, Allowance: 3, Words: 20, Known: 5, Review: 4, Unmet: 9}},
		Week:  []domain.PracticeDay{{Day: day(14), Practised: true}, {Day: day(15)}},
	}}
	response, err := servingPractice(s).GetFlashcards(calledWith(t), openapi.GetFlashcardsRequestObject{})
	want := `{"dueToday":{"new":3,"review":4,"total":7},"lists":[{"class":{"id":"` + class + `","name":"Lớp A"},"due":7,"id":"` + list +
		`","known":5,"name":"Animals","words":20}],"minutes":3,"nextDue":{"count":2,"on":"2026-12-19"},"streak":{"current":2,"week":[{"date":"2026-12-14","practised":true},{"date":"2026-12-15","practised":false}]}}` + "\n"
	if got := visit(t, err, response.VisitGetFlashcardsResponse); got.status != 200 || got.raw != want {
		t.Errorf("answers %d\n%s want\n%s", got.status, got.raw, want)
	}

	response, err = servingPractice(&practice{}).GetFlashcards(calledWith(t), openapi.GetFlashcardsRequestObject{})
	if got := visit(t, err, response.VisitGetFlashcardsResponse); got.status != 200 || !containsAll(got.raw, `"lists":[]`, `"nextDue":null`) {
		t.Errorf("a student with nothing to practise gets %s", got.raw)
	}
}

func TestACardSaysWhenEachGradeBringsItBack(t *testing.T) {
	s := &practice{session: domain.Session{Remaining: 6, Cards: []domain.Card{
		{Word: domain.Word{ID: uuid.NewString(), WordText: domain.WordText{Term: "ant"}}, IsNew: true, Review: domain.NewReview()},
		{Word: domain.Word{ID: uuid.NewString(), WordText: domain.WordText{Term: "bee"}}, Review: domain.Review{Ease: 250, IntervalDays: 10, Repetitions: 2}},
	}}}
	response, err := servingPractice(s).GetFlashcardSession(calledWith(t), openapi.GetFlashcardSessionRequestObject{})
	got := visit(t, err, response.VisitGetFlashcardSessionResponse)
	if got.status != 200 || !containsAll(got.raw, `"remaining":6`, `"intervals":{"easy":7,"good":3,"hard":1},"isNew":true`, `"intervals":{"easy":33,"good":25,"hard":12},"isNew":false`) {
		t.Errorf("answers %s", got.raw)
	}
	both := openapi.GetFlashcardSessionParams{ListId: &listID, LessonId: &wordID}
	response, err = servingPractice(s).GetFlashcardSession(calledWith(t), openapi.GetFlashcardSessionRequestObject{Params: both})
	if got := visit(t, err, response.VisitGetFlashcardSessionResponse); got.status != 400 || got.body.Error.Details["lessonId"] == nil {
		t.Errorf("a list and a lesson answer %s", got.raw)
	}
}

func TestAGradeIsTheCallersOwn(t *testing.T) {
	for name, want := range map[openapi.FlashcardGrade]domain.Grade{"again": domain.Again, "hard": domain.Hard, "good": domain.Good, "easy": domain.Easy} {
		s := &practice{}
		review := uuid.New()
		response, err := servingPractice(s).ReviewFlashcard(calledWith(t), openapi.ReviewFlashcardRequestObject{
			Body: &openapi.ReviewFlashcardJSONRequestBody{Grade: name, WordId: wordID, ReviewId: review},
		})
		if got := visit(t, err, response.VisitReviewFlashcardResponse); got.status != 200 || got.raw != `{"dueAt":"2026-12-19T10:00:00Z","intervalDays":3,"known":false}`+"\n" {
			t.Errorf("%s answers %s", name, got.raw)
		}
		if s.graded.Grade != want || s.graded.StudentID != teacher.String() || s.graded.WordID != wordID.String() || s.graded.ReviewID != review.String() {
			t.Errorf("%s is kept as %+v", name, s.graded)
		}
	}
}

func TestAClassKeepsTheSettingNotSent(t *testing.T) {
	s := &practice{}
	words := openapi.UpdateWordListClassJSONBodyNewWordsPerDay(15)
	response, err := servingPractice(s).UpdateWordListClass(calledWith(t, access.TeachingAssignmentsWrite), openapi.UpdateWordListClassRequestObject{
		Id: listID, ClassId: wordID, Body: &openapi.UpdateWordListClassJSONRequestBody{NewWordsPerDay: &words},
	})
	got := visit(t, err, response.VisitUpdateWordListClassResponse)
	if got.status != 200 || s.settings.NewWordsPerDay == nil || *s.settings.NewWordsPerDay != 15 || s.settings.DailyReminder != nil {
		t.Errorf("answers %s with the settings %+v", got.raw, s.settings)
	}
	if !containsAll(got.raw, `"students":null`, `"knownPercent":null`) {
		t.Errorf("a caller who may not read students' figures gets %s", got.raw)
	}
}
