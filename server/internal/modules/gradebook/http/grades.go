package http

import (
	"context"
	"errors"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
)

// GetStudentGrades implements GET /app/grades: the caller's own results only.
func (h Gradebook) GetStudentGrades(ctx context.Context, request openapi.GetStudentGradesRequestObject) (openapi.GetStudentGradesResponseObject, error) {
	who, ok := httpapi.ActorFromContext(ctx)
	if h.app == nil || !ok {
		return nil, httpx.ErrNotImplemented
	}
	p := request.Params
	q := query.StudentGrades{StudentID: who.ID, Before: p.Before}
	if p.ClassId != nil {
		q.ClassID = p.ClassId.String()
	}
	if p.Limit != nil {
		q.Limit = *p.Limit
	}
	grades, err := h.app.Queries.StudentGrades.Handle(ctx, q)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return openapi.GetStudentGrades404JSONResponse{NotFoundJSONResponse: openapi.NotFoundJSONResponse(httpapi.NotFound(ctx,
			httpx.Text(ctx, "Không tìm thấy lớp này.", "This class was not found.")))}, nil
	case err != nil:
		return nil, err
	}
	return openapi.GetStudentGrades200JSONResponse(gradesBody(grades)), nil
}

func gradesBody(g domain.StudentGrades) openapi.StudentGrades {
	out := openapi.StudentGrades{
		Classes:    make([]openapi.InsightsClass, len(g.Classes)),
		Average:    float32Ptr(g.Average),
		Items:      make([]openapi.StudentGradeItem, len(g.Items)),
		NextBefore: g.NextBefore,
	}
	out.Skills = make([]struct {
		Percent float32               `json:"percent"`
		Skill   openapi.QuestionSkill `json:"skill"`
	}, len(g.Skills))
	for i, c := range g.Classes {
		out.Classes[i] = openapi.InsightsClass{Id: httpapi.ParseUUID(c.ID), Name: c.Name}
	}
	for i, s := range g.Skills {
		out.Skills[i].Percent, out.Skills[i].Skill = float32(s.Percent), openapi.QuestionSkill(s.Skill)
	}
	for i, it := range g.Items {
		out.Items[i] = gradeItemBody(it)
	}
	return out
}

// gradeItemBody leaves score, max, percent and band out of the JSON unless
// the item shows its score: absent, not null.
func gradeItemBody(it domain.StudentGradeItem) openapi.StudentGradeItem {
	out := openapi.StudentGradeItem{
		AssignmentId: httpapi.ParseUUID(it.AssignmentID), AttemptId: httpapi.ParseUUID(it.AttemptID),
		Title: it.Title, SubmittedAt: it.SubmittedAt.UTC(), Display: openapi.StudentGradeItemDisplay(it.Display),
	}
	if it.Class != nil {
		out.Class = &openapi.InsightsClass{Id: httpapi.ParseUUID(it.Class.ID), Name: it.Class.Name}
	}
	if it.Display != domain.DisplayScore {
		return out
	}
	score, max := float32(it.Score), float32(it.Max)
	out.Score, out.Max, out.Percent = &score, &max, float32Ptr(it.Percent)
	if it.Band != nil {
		band := openapi.Band(*it.Band)
		out.Band = &band
	}
	return out
}
