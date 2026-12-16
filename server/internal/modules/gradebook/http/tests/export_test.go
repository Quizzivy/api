package http_test

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/gradebook/application"
	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	gradebookhttp "quizzivy/internal/modules/gradebook/http"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/cqrs"
)

func exported(books ...domain.Gradebook) query.Exported {
	term := domain.Term{ID: termID, Name: "HK1 2026–2027"}
	return query.Exported{Term: &term, Books: books}
}

func classBook(name string) domain.Gradebook {
	closes := time.Date(2091, 2, 10, 10, 0, 0, 0, time.UTC)
	ratio := 0.875
	class := domain.Class{ID: classID, Name: name}
	return domain.Gradebook{
		Class: &class,
		Columns: []domain.Column{
			{AssignmentID: first, Title: "=Unit 1", Category: domain.CategoryTest, Weight: 30, ClosesAt: closes},
			{AssignmentID: second, Title: "Bài tập", Category: domain.CategoryHomework, Weight: 10, ClosesAt: closes},
		},
		Rows: []domain.Row{{StudentID: student, FullName: "@An", Email: "an@example.test", Cells: []domain.Cell{
			{AssignmentID: first, State: domain.Graded, AttemptID: paper, Score: 8.75, Max: 10, Ratio: &ratio, Note: "+tốt"},
			{AssignmentID: second, State: domain.Pending, AttemptID: waiting},
		}}},
		Total: 1, Limit: 1, Page: 1,
	}
}

func download(t *testing.T, e query.Exported, params openapi.ExportGradebookParams, language string) *httptest.ResponseRecorder {
	t.Helper()
	app := &application.Application{Queries: application.Queries{
		Export: cqrs.HandlerFunc[query.Export, query.Exported](func(context.Context, query.Export) (query.Exported, error) { return e, nil }),
	}}
	transport := gradebookhttp.NewGradebook(app)
	handler := httpx.WithRequestMeta(func(*http.Request) string { return "203.0.113.9" })(httpx.RequireAuth(nil, func(string) (httpx.Principal, error) {
		return httpx.Principal{UserID: caller, Access: access.Principal{UserID: caller, BuiltinKey: access.BuiltinTeacher}}, nil
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, err := transport.ExportGradebook(r.Context(), openapi.ExportGradebookRequestObject{Params: params})
		if err != nil {
			t.Fatal(err)
		}
		if err := out.VisitExportGradebookResponse(w); err != nil {
			t.Fatal(err)
		}
	})))
	request := httptest.NewRequest(http.MethodGet, "/teacher/gradebook/export", nil)
	request.Header.Set("Authorization", "Bearer fixture")
	if language != "" {
		request.Header.Set("Accept-Language", language)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestAClassCSVFollowsTheScreenAndRunsNoFormula(t *testing.T) {
	yes := true
	response := download(t, exported(classBook("Lớp IELTS Đông")), openapi.ExportGradebookParams{Comments: &yes}, "en")
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	h := response.Header()
	if h.Get("Content-Type") != "text/csv; charset=utf-8" || h.Get("Cache-Control") != "no-store" ||
		h.Get("Content-Disposition") != `attachment; filename="gradebook-lop-ielts-dong-hk1-2026-2027.csv"` {
		t.Errorf("headers %v", h)
	}
	want := "\xEF\xBB\xBF" +
		`Student,Email,'=Unit 1 (Test · 30%),'=Unit 1 · comment,Bài tập (Homework · 10%),Bài tập · comment,Final` + "\r\n" +
		`'@An,an@example.test,87.5,'+tốt,Pending,,87.5` + "\r\n"
	if got := response.Body.String(); got != want {
		t.Errorf("csv\n%q\nwant\n%q", got, want)
	}
	vi := download(t, exported(classBook("Lớp A")), openapi.ExportGradebookParams{}, "vi")
	if !strings.Contains(vi.Body.String(), "Học viên,Email,'=Unit 1 (Kiểm tra · 30%),Bài tập (Bài tập · 10%),Tổng kết") ||
		!strings.Contains(vi.Body.String(), ",Chờ chấm,") || strings.Contains(vi.Body.String(), "nhận xét") {
		t.Errorf("the Vietnamese file without comments:\n%s", vi.Body.String())
	}
}

func TestEveryClassAsCSVIsAZipOfOneFilePerClass(t *testing.T) {
	all := openapi.ExportGradebookParamsScopeAll
	response := download(t, exported(classBook("Lớp A"), classBook("Lớp B")), openapi.ExportGradebookParams{Scope: &all}, "en")
	if response.Header().Get("Content-Type") != "application/zip" ||
		response.Header().Get("Content-Disposition") != `attachment; filename="gradebook-all-hk1-2026-2027.zip"` {
		t.Errorf("headers %v", response.Header())
	}
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 2 || archive.File[0].Name != "lop-a.csv" || archive.File[1].Name != "lop-b.csv" {
		t.Errorf("files %v", archive.File)
	}
}

func TestTheWorkbookHasASheetPerClassAndNumericPercentages(t *testing.T) {
	all, xlsx := openapi.ExportGradebookParamsScopeAll, openapi.ExportGradebookParamsFormatXlsx
	response := download(t, exported(classBook("Lớp A"), classBook("Lớp [A]")), openapi.ExportGradebookParams{Scope: &all, Format: &xlsx}, "en")
	if response.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" ||
		response.Header().Get("Content-Disposition") != `attachment; filename="gradebook-all-hk1-2026-2027.xlsx"` {
		t.Errorf("headers %v", response.Header())
	}
	f, err := excelize.OpenReader(bytes.NewReader(response.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if got := strings.Join(f.GetSheetList(), "|"); got != "Lớp A|Lớp A (2)" {
		t.Fatalf("sheets %s, want one per class, the brackets removed and the twin numbered", got)
	}
	rows, _ := f.GetRows("Lớp A")
	if len(rows) != 2 || rows[0][2] != "'=Unit 1 (Test · 30%)" || rows[1][0] != "'@An" || rows[1][2] != "87.5" || rows[1][3] != "Pending" {
		t.Errorf("rows %q", rows)
	}
	for _, cell := range []string{"C2", "E2"} {
		if kind, _ := f.GetCellType("Lớp A", cell); kind == excelize.CellTypeSharedString || kind == excelize.CellTypeInlineString {
			t.Errorf("%s is text (%v), want a number", cell, kind)
		}
	}
}
