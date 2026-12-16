// Package http is the gradebook's transport: GET /teacher/gradebook
// (T-R9.2). Its export, Reports and Grades answer 501 until T-R9.3 to
// T-R9.5 build them.
package http

import (
	"context"
	"errors"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/gradebook/application"
	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
)

// Gradebook is the module's handlers.
type Gradebook struct {
	app *application.Application
}

// NewGradebook builds the transport. A nil application answers 501.
func NewGradebook(app *application.Application) Gradebook { return Gradebook{app: app} }

func notFound(ctx context.Context) openapi.NotFoundJSONResponse {
	return openapi.NotFoundJSONResponse(httpapi.NotFound(ctx,
		httpx.Text(ctx, "Không tìm thấy lớp hoặc học kỳ này.", "This class or term was not found.")))
}

// GetGradebook implements GET /teacher/gradebook.
func (h Gradebook) GetGradebook(ctx context.Context, request openapi.GetGradebookRequestObject) (openapi.GetGradebookResponseObject, error) {
	who, ok := httpapi.ActorFromContext(ctx)
	if h.app == nil || !ok {
		return nil, httpx.ErrNotImplemented
	}
	p := request.Params
	q := query.Gradebook{Query: domain.Query{Scope: who.Scope}, ViewerID: who.ID}
	if p.ClassId != nil {
		q.ClassID = p.ClassId.String()
	}
	if p.TermId != nil {
		q.TermID = p.TermId.String()
	}
	if p.Page != nil {
		q.Page = *p.Page
	}
	if p.Limit != nil {
		q.Limit = *p.Limit
	}
	book, err := h.app.Queries.Gradebook.Handle(ctx, q)
	switch {
	case err == nil:
		return openapi.GetGradebook200JSONResponse(gradebookBody(book)), nil
	case errors.Is(err, domain.ErrNotFound):
		return openapi.GetGradebook404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	default:
		return nil, err
	}
}

func gradebookBody(g domain.Gradebook) openapi.Gradebook {
	shares := g.CategoryShares()
	out := openapi.Gradebook{
		Classes: make([]openapi.InsightsClass, len(g.Classes)),
		Terms: make([]struct {
			Id   openapi.Uuid     `json:"id"`
			Name openapi.TermName `json:"name"`
		}, len(g.Terms)),
		Columns:  make([]openapi.GradebookColumn, len(g.Columns)),
		Items:    make([]openapi.GradebookRow, len(g.Rows)),
		Page:     g.Page,
		PageSize: g.Limit,
		Total:    g.Total,
	}
	out.CategoryShares.Test, out.CategoryShares.Homework = float32(shares.Test), float32(shares.Homework)
	for i, c := range g.Classes {
		out.Classes[i] = openapi.InsightsClass{Id: httpapi.ParseUUID(c.ID), Name: c.Name}
	}
	if g.Class != nil {
		out.Class = &struct {
			Archived bool         `json:"archived"`
			Id       openapi.Uuid `json:"id"`
			Name     string       `json:"name"`
		}{Archived: g.Class.Archived, Id: httpapi.ParseUUID(g.Class.ID), Name: g.Class.Name}
	}
	for i, t := range g.Terms {
		out.Terms[i].Id, out.Terms[i].Name = httpapi.ParseUUID(t.ID), t.Name
	}
	if g.Term != nil {
		out.Term = &struct {
			EndsOn   openapi.LocalDate `json:"endsOn"`
			Id       openapi.Uuid      `json:"id"`
			Name     openapi.TermName  `json:"name"`
			StartsOn openapi.LocalDate `json:"startsOn"`
		}{
			EndsOn: openapi_types.Date{Time: g.Term.EndsOn}, Id: httpapi.ParseUUID(g.Term.ID),
			Name: g.Term.Name, StartsOn: openapi_types.Date{Time: g.Term.StartsOn},
		}
	}
	for i, c := range g.Columns {
		out.Columns[i] = openapi.GradebookColumn{
			AssignmentId: httpapi.ParseUUID(c.AssignmentID), Title: c.Title,
			Category: openapi.GradebookColumnCategory(c.Category), Weight: c.Weight, ClosesAt: c.ClosesAt.UTC(),
		}
	}
	for i, r := range g.Rows {
		row := openapi.GradebookRow{
			Student: openapi.PersonRef{Id: httpapi.ParseUUID(r.StudentID), Name: r.FullName},
			Cells:   make([]openapi.GradebookCell, len(r.Cells)),
			Final:   float32Ptr(g.Final(r)),
		}
		for j, c := range r.Cells {
			row.Cells[j] = cellBody(c)
		}
		out.Items[i] = row
	}
	return out
}

func cellBody(c domain.Cell) openapi.GradebookCell {
	out := openapi.GradebookCell{
		AssignmentId: httpapi.ParseUUID(c.AssignmentID), State: openapi.GradebookCellState(c.State),
		AwaitingGrading: c.AwaitingGrading,
	}
	if c.AttemptID != "" {
		id := openapi_types.UUID(httpapi.ParseUUID(c.AttemptID))
		out.AttemptId = &id
	}
	if c.SubmittedAt != nil {
		at := c.SubmittedAt.UTC()
		out.SubmittedAt = &at
	}
	if c.State == domain.Graded {
		score, max := float32(c.Score), float32(c.Max)
		out.Score, out.Max = &score, &max
		if c.Ratio != nil {
			percent := float32(domain.Round1(100 * *c.Ratio))
			out.Percent = &percent
		}
	}
	return out
}

func float32Ptr(v *float64) *float32 {
	if v == nil {
		return nil
	}
	out := float32(*v)
	return &out
}

// ExportGradebook answers 501 until T-R9.3.
func (h Gradebook) ExportGradebook(context.Context, openapi.ExportGradebookRequestObject) (openapi.ExportGradebookResponseObject, error) {
	return nil, httpx.ErrNotImplemented
}

// GetReports answers 501 until T-R9.4.
func (h Gradebook) GetReports(context.Context, openapi.GetReportsRequestObject) (openapi.GetReportsResponseObject, error) {
	return nil, httpx.ErrNotImplemented
}

// GetStudentGrades answers 501 until T-R9.5.
func (h Gradebook) GetStudentGrades(context.Context, openapi.GetStudentGradesRequestObject) (openapi.GetStudentGradesResponseObject, error) {
	return nil, httpx.ErrNotImplemented
}
