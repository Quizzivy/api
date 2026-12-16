package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/platform/tabular"
)

const exportWriteBudget = 5 * time.Minute

// ExportGradebook implements GET /teacher/gradebook/export (T-R9.3). The
// class, the term and every cap are settled before the first byte; the file
// is then written straight to the response. A failure after the first byte
// ends the connection without its last chunk, which a client reads as an
// incomplete download.
func (h Gradebook) ExportGradebook(ctx context.Context, request openapi.ExportGradebookRequestObject) (openapi.ExportGradebookResponseObject, error) {
	who, ok := httpapi.ActorFromContext(ctx)
	if h.app == nil || !ok {
		return nil, httpx.ErrNotImplemented
	}
	p := request.Params
	q := query.Export{Query: domain.Query{Scope: who.Scope}, ViewerID: who.ID, All: p.Scope != nil && *p.Scope == openapi.ExportGradebookParamsScopeAll}
	if p.ClassId != nil {
		q.ClassID = p.ClassId.String()
	}
	if p.TermId != nil {
		q.TermID = p.TermId.String()
	}
	if p.AllTerms != nil {
		q.AllTerms = *p.AllTerms
	}
	exported, err := h.app.Queries.Export.Handle(ctx, q)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return openapi.ExportGradebook404JSONResponse{NotFoundJSONResponse: notFound(ctx)}, nil
	case errors.Is(err, domain.ErrExportTooLarge):
		return openapi.ExportGradebook422JSONResponse(httpapi.Error(ctx, openapi.EXPORTTOOLARGE, httpx.Text(ctx,
			"Bảng điểm này quá lớn để tải một lần. Hãy tải từng lớp.",
			"This gradebook is too large for one file. Download one class at a time."))), nil
	case err != nil:
		return nil, err
	}
	sheet := sheetWords{
		student: httpx.Text(ctx, "Học viên", "Student"), email: "Email", final: httpx.Text(ctx, "Tổng kết", "Final"),
		comment: httpx.Text(ctx, "nhận xét", "comment"), pending: httpx.Text(ctx, "Chờ chấm", "Pending"),
		test: httpx.Text(ctx, "Kiểm tra", "Test"), homework: httpx.Text(ctx, "Bài tập", "Homework"),
		comments: p.Comments != nil && *p.Comments,
	}
	xlsx := p.Format != nil && *p.Format == openapi.ExportGradebookParamsFormatXlsx
	return exportFile(exported, sheet, q.All, xlsx), nil
}

// sheetWords are the words a file is written in, in the caller's language.
type sheetWords struct {
	student, email, final, comment, pending, test, homework string
	comments                                                bool
}

func (s sheetWords) header(b domain.Gradebook) []string {
	out := []string{s.student, s.email}
	for _, c := range b.Columns {
		category := s.test
		if c.Category == domain.CategoryHomework {
			category = s.homework
		}
		out = append(out, fmt.Sprintf("%s (%s · %d%%)", c.Title, category, c.Weight))
		if s.comments {
			out = append(out, c.Title+" · "+s.comment)
		}
	}
	return append(out, s.final)
}

// row is one student's values: text, or a number for a percentage.
func (s sheetWords) row(b domain.Gradebook, r domain.Row) []tabular.Value {
	out := []tabular.Value{tabular.Text(r.FullName), tabular.Text(r.Email)}
	for _, c := range r.Cells {
		switch {
		case c.State == domain.Graded && c.Ratio != nil:
			out = append(out, tabular.Number(domain.Round1(100**c.Ratio)))
		case c.State == domain.Pending:
			out = append(out, tabular.Text(s.pending))
		default:
			out = append(out, tabular.Text(""))
		}
		if s.comments {
			out = append(out, tabular.Text(c.Note))
		}
	}
	if final := b.Final(r); final != nil {
		return append(out, tabular.Number(*final))
	}
	return append(out, tabular.Text(""))
}

func texts(values []tabular.Value) []string {
	out := make([]string, len(values))
	for i, v := range values {
		if v.Number != nil {
			out[i] = strconv.FormatFloat(*v.Number, 'f', -1, 64)
		} else {
			out[i] = v.Text
		}
	}
	return out
}

type gradebookFile struct {
	contentType string
	filename    string
	write       func(w io.Writer) error
}

func (f gradebookFile) VisitExportGradebookResponse(w http.ResponseWriter) error {
	header := w.Header()
	header.Set("Content-Type", f.contentType)
	header.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, f.filename))
	header.Set("Cache-Control", "no-store")
	control := http.NewResponseController(w)
	_ = control.SetWriteDeadline(time.Now().Add(exportWriteBudget))
	w.WriteHeader(http.StatusOK)
	if err := f.write(w); err != nil {
		slog.Default().Error("gradebook export interrupted", "file", f.filename, "error", err)
		panic(http.ErrAbortHandler)
	}
	return nil
}

// Filename is gradebook-{class or all}-{term}.{ext}, folded to ASCII.
func Filename(e query.Exported, all bool, ext string) string {
	class := "all"
	if !all && len(e.Books) == 1 && e.Books[0].Class != nil {
		class = orElse(tabular.FileStem(e.Books[0].Class.Name), "class")
	}
	term := "all-terms"
	if e.Term != nil {
		term = orElse(tabular.FileStem(e.Term.Name), "term")
	}
	return "gradebook-" + class + "-" + term + "." + ext
}

func orElse(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func exportFile(e query.Exported, s sheetWords, all, xlsx bool) gradebookFile {
	switch {
	case xlsx:
		return gradebookFile{contentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", filename: Filename(e, all, "xlsx"),
			write: func(w io.Writer) error { return writeWorkbook(w, e, s) }}
	case all:
		return gradebookFile{contentType: "application/zip", filename: Filename(e, all, "zip"),
			write: func(w io.Writer) error { return writeZip(w, e, s) }}
	default:
		return gradebookFile{contentType: "text/csv; charset=utf-8", filename: Filename(e, all, "csv"),
			write: func(w io.Writer) error { return writeBook(w, e.Books[0], s) }}
	}
}

func writeBook(w io.Writer, b domain.Gradebook, s sheetWords) error {
	file, err := tabular.NewCSV(w)
	if err != nil {
		return err
	}
	if err := file.Row(s.header(b)...); err != nil {
		return err
	}
	for _, r := range b.Rows {
		if err := file.Row(texts(s.row(b, r))...); err != nil {
			return err
		}
	}
	return file.Flush()
}

func writeZip(w io.Writer, e query.Exported, s sheetWords) error {
	archive := tabular.NewZip(w)
	for _, b := range e.Books {
		file, err := archive.CSV(b.Class.Name)
		if err != nil {
			return err
		}
		if err := file.Row(s.header(b)...); err != nil {
			return err
		}
		for _, r := range b.Rows {
			if err := file.Row(texts(s.row(b, r))...); err != nil {
				return err
			}
		}
		if err := file.Flush(); err != nil {
			return err
		}
	}
	return archive.Close()
}

func writeWorkbook(w io.Writer, e query.Exported, s sheetWords) error {
	book := tabular.NewWorkbook()
	for _, b := range e.Books {
		if err := book.Sheet(b.Class.Name); err != nil {
			return err
		}
		header := s.header(b)
		values := make([]tabular.Value, len(header))
		for i, h := range header {
			values[i] = tabular.Text(h)
		}
		if err := book.Row(values...); err != nil {
			return err
		}
		for _, r := range b.Rows {
			if err := book.Row(s.row(b, r)...); err != nil {
				return err
			}
		}
	}
	_, err := book.WriteTo(w)
	return err
}
