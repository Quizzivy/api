package http

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/shared/opt"
)

// GetWordListStats implements GET /teacher/word-lists/{id}/stats.
func (h Vocabulary) GetWordListStats(ctx context.Context, request openapi.GetWordListStatsRequestObject) (openapi.GetWordListStatsResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := h.app.Queries.Stats.Handle(ctx, query.Stats{
		Scope: actor.Scope, ListID: request.Id.String(), ClassID: opt.Deref(idText(request.Params.ClassId)),
	})
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.GetWordListStats200JSONResponse{
		StudentsAssigned: stats.Assigned, StudentsPractising: stats.Practising, WordCount: stats.Words, MasteredPercent: stats.KnownPercent,
	}
	out.Bands.NotStarted, out.Bands.Learning = stats.Bands[domain.BandNotStarted], stats.Bands[domain.BandLearning]
	out.Bands.Hard, out.Bands.Mastered = stats.Bands[domain.BandHard], stats.Bands[domain.BandMastered]
	if stats.Hardest != nil {
		out.HardestWord = &struct {
			ForgottenBy int          `json:"forgottenBy"`
			Id          openapi.Uuid `json:"id"`
			Term        string       `json:"term"`
		}{stats.Hardest.ForgottenBy, httpapi.ParseUUID(stats.Hardest.ID), stats.Hardest.Term}
	}
	return out, nil
}

// ListWordListClasses implements GET /teacher/word-lists/{id}/classes.
func (h Vocabulary) ListWordListClasses(ctx context.Context, request openapi.ListWordListClassesRequestObject) (openapi.ListWordListClassesResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	classes, err := h.app.Queries.Classes.Handle(ctx, query.Classes{Scope: actor.Scope, ListID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.ListWordListClasses200JSONResponse{Items: toClasses(ctx, classes)}, nil
}

func toClasses(ctx context.Context, classes []domain.ClassProgress) []openapi.WordListClass {
	out := make([]openapi.WordListClass, len(classes))
	figures := readsFigures(ctx)
	for i, class := range classes {
		out[i] = openapi.WordListClass{
			Class: ref(class.Class), Archived: class.Archived, NewWordsPerDay: openapi.WordListClassNewWordsPerDay(class.NewWordsPerDay), DailyReminder: class.DailyReminder,
		}
		if figures {
			out[i].Students, out[i].PractisedThisWeek = &class.Students, &class.PractisedThisWeek
			out[i].KnownPercent = class.KnownPercent
		}
	}
	return out
}

// ListWordListStudents implements GET
// /teacher/word-lists/{id}/classes/{classId}/students.
func (h Vocabulary) ListWordListStudents(ctx context.Context, request openapi.ListWordListStudentsRequestObject) (openapi.ListWordListStudentsResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := h.app.Queries.Students.Handle(ctx, query.Students{Scope: actor.Scope, Filter: domain.StudentFilter{
		ListID: request.Id.String(), ClassID: request.ClassId.String(), Query: httpapi.DerefString(request.Params.Q), Practised: request.Params.Practised,
		Page: opt.Int(request.Params.Page), Limit: opt.Int(request.Params.Limit),
	}})
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.ListWordListStudents200JSONResponse{
		Items: make([]openapi.WordListStudent, len(listed.Items)), Page: listed.Page.Number, PageSize: listed.Page.Size, Total: listed.Page.Total,
	}
	for i, student := range listed.Items {
		out.Items[i] = openapi.WordListStudent{
			Student: ref(student.Student), WordsMet: student.WordsMet, WordsKnown: student.WordsKnown, PractisedThisWeek: student.PractisedThisWeek,
		}
		if student.LastPractisedOn != nil {
			out.Items[i].LastPractisedOn = httpapi.Ptr(openapi_types.Date{Time: *student.LastPractisedOn})
		}
	}
	return out, nil
}
