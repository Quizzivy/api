package http

import (
	"context"
	"errors"
	"fmt"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
)

// GetReports implements GET /teacher/reports.
func (h Gradebook) GetReports(ctx context.Context, request openapi.GetReportsRequestObject) (openapi.GetReportsResponseObject, error) {
	who, ok := httpapi.ActorFromContext(ctx)
	if h.app == nil || !ok {
		return nil, httpx.ErrNotImplemented
	}
	p := request.Params
	q := query.Reports{ReportRequest: domain.ReportRequest{Scope: who.Scope, Range: domain.Range8w}, ViewerID: who.ID}
	if p.ClassId != nil {
		q.ClassID = p.ClassId.String()
	}
	if p.Range != nil {
		q.Range = domain.Range(*p.Range)
	}
	report, err := h.app.Queries.Reports.Handle(ctx, q)
	switch {
	case err == nil:
		return openapi.GetReports200JSONResponse(reportBody(report)), nil
	case errors.Is(err, domain.ErrNotFound):
		return openapi.GetReports404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, domain.ErrNoCurrentTerm):
		return openapi.GetReports422JSONResponse(httpapi.Error(ctx, openapi.NOCURRENTTERM, httpx.Text(ctx,
			"Hôm nay không thuộc học kỳ nào. Hãy chọn 4, 8 hoặc 12 tuần.",
			"Today is in no term. Choose 4, 8 or 12 weeks."))), nil
	default:
		return nil, err
	}
}

func day(t time.Time) openapi.LocalDate { return openapi_types.Date{Time: t} }

func reportBody(r domain.Report) openapi.TeacherReport {
	var out openapi.TeacherReport
	out.Range.From, out.Range.To = day(r.Range.From), day(r.Range.To)
	if r.Previous != nil {
		out.Previous = &struct {
			From openapi.LocalDate `json:"from"`
			To   openapi.LocalDate `json:"to"`
		}{From: day(r.Previous.From), To: day(r.Previous.To)}
	}
	out.Kpis.AverageScore = openapi.ReportKpi{Value: float32Ptr(r.AverageScore.Value), Delta: float32Ptr(r.AverageScore.Delta)}
	out.Kpis.CompletionRate = openapi.ReportKpi{Value: float32Ptr(r.CompletionRate.Value), Delta: float32Ptr(r.CompletionRate.Delta)}
	out.Kpis.ActiveStudents.Active, out.Kpis.ActiveStudents.Total, out.Kpis.ActiveStudents.Delta = r.Active, r.Total, r.ActiveDelta
	if a := r.Attendance; a != nil {
		out.Kpis.Attendance = &struct {
			Delta    *float32 `json:"delta"`
			Rate     float32  `json:"rate"`
			Sessions int      `json:"sessions"`
		}{Delta: float32Ptr(a.Delta), Rate: float32(a.Rate), Sessions: a.Sessions}
	}
	out.Weekly = make([]struct {
		Average *float32          `json:"average"`
		From    openapi.LocalDate `json:"from"`
		IsoWeek string            `json:"isoWeek"`
	}, len(r.Weekly))
	for i, w := range r.Weekly {
		year, week := w.Monday.ISOWeek()
		out.Weekly[i].Average, out.Weekly[i].From, out.Weekly[i].IsoWeek = float32Ptr(w.Average), day(w.Monday), fmt.Sprintf("%04d-W%02d", year, week)
	}
	out.Skills = make([]struct {
		Answers int                   `json:"answers"`
		Percent float32               `json:"percent"`
		Skill   openapi.QuestionSkill `json:"skill"`
	}, len(r.Skills))
	for i, s := range r.Skills {
		out.Skills[i].Answers, out.Skills[i].Percent, out.Skills[i].Skill = s.Answers, float32(s.Percent), openapi.QuestionSkill(s.Skill)
	}
	out.WatchList = make([]struct {
		Class   openapi.InsightsClass                `json:"class"`
		Reason  openapi.TeacherReportWatchListReason `json:"reason"`
		Student openapi.PersonRef                    `json:"student"`
		Value   float32                              `json:"value"`
	}, len(r.WatchList))
	for i, w := range r.WatchList {
		out.WatchList[i].Class = openapi.InsightsClass{Id: httpapi.ParseUUID(w.Class.ID), Name: w.Class.Name}
		out.WatchList[i].Reason = openapi.TeacherReportWatchListReason(w.Reason)
		out.WatchList[i].Student = openapi.PersonRef{Id: httpapi.ParseUUID(w.StudentID), Name: w.FullName}
		out.WatchList[i].Value = float32(w.Value)
	}
	return out
}
