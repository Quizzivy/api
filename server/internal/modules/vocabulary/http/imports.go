package http

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	nethttp "net/http"
	"unicode/utf8"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/opt"
)

// MaxImportText is how many characters a pasted text may hold.
const MaxImportText = 400_000

func readForm(reader *multipart.Reader) (map[string][]byte, error) {
	parts := map[string][]byte{}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return parts, nil
		}
		if err != nil {
			return nil, formError(err)
		}
		if _, again := parts[part.FormName()]; again {
			return nil, errForm
		}
		value, err := io.ReadAll(part)
		if err != nil {
			return nil, formError(err)
		}
		parts[part.FormName()] = value
	}
}

func formError(err error) error {
	var tooLarge *nethttp.MaxBytesError
	if errors.As(err, &tooLarge) {
		return errTooLarge
	}
	return errForm
}

func flag(parts map[string][]byte, name string) (bool, error) {
	switch string(parts[name]) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, errForm
}

func importOf(reader *multipart.Reader) (command.ImportWords, error) {
	if reader == nil {
		return command.ImportWords{}, errForm
	}
	parts, err := readForm(reader)
	if err != nil {
		return command.ImportWords{}, err
	}
	header, err := flag(parts, "firstRowIsHeader")
	if err != nil {
		return command.ImportWords{}, err
	}
	preview, err := flag(parts, "preview")
	if err != nil {
		return command.ImportWords{}, err
	}
	file, hasFile := parts["file"]
	text, hasText := parts["text"]
	if hasFile == hasText || hasText && (!utf8.Valid(text) || utf8.RuneCount(text) > MaxImportText) {
		return command.ImportWords{}, errForm
	}
	cmd := command.ImportWords{Preview: preview}
	cmd.New.Name = httpapi.Ptr(string(parts["name"]))
	cmd.New.Level = opt.String(string(parts["level"]))
	if hasFile {
		cmd.Sheet, err = SheetFromFile(file, header)
	} else {
		cmd.Sheet, err = SheetFromText(string(text), header)
	}
	return cmd, err
}

func toImported(done domain.Imported) openapi.WordImportResult {
	rows, truncated := done.Report()
	out := openapi.WordImportResult{
		Added: len(done.Words), Skipped: done.Skipped, Rejected: done.Rejected, Rows: make([]openapi.WordImportRow, len(rows)), RowsTruncated: truncated,
	}
	if done.ListID != "" {
		out.ListId = httpapi.Ptr(httpapi.RawUUID(done.ListID))
	}
	for i, row := range rows {
		out.Rows[i] = openapi.WordImportRow{
			Row: row.Line, Term: row.Term, PartOfSpeech: opt.String(row.PartOfSpeech), Meaning: opt.String(row.Meaning),
			Outcome: openapi.WordImportRowOutcome(row.Outcome),
		}
		if row.Reason != "" {
			out.Rows[i].Reason = httpapi.Ptr(openapi.WordImportReason(row.Reason))
		}
	}
	return out
}

// ImportWords implements POST /teacher/word-lists/{id}/import.
func (h Vocabulary) ImportWords(ctx context.Context, request openapi.ImportWordsRequestObject) (openapi.ImportWordsResponseObject, error) {
	done, refused, err := h.importSheet(ctx, request.Body, request.Id.String())
	if refused != nil || err != nil {
		return refused, err
	}
	return openapi.ImportWords200JSONResponse(done), nil
}

// ImportNewWordList implements POST /teacher/word-lists/import.
func (h Vocabulary) ImportNewWordList(ctx context.Context, request openapi.ImportNewWordListRequestObject) (openapi.ImportNewWordListResponseObject, error) {
	done, refused, err := h.importSheet(ctx, request.Body, "")
	if refused != nil || err != nil {
		return refused, err
	}
	return openapi.ImportNewWordList200JSONResponse(done), nil
}

func (h Vocabulary) importSheet(ctx context.Context, body *multipart.Reader, listID string) (done openapi.WordImportResult, refused *refusal, err error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return done, nil, httpx.ErrNotImplemented
	}
	cmd, err := importOf(body)
	if err == nil {
		cmd.By, cmd.ListID = actor, listID
		var imported domain.Imported
		if imported, err = h.app.Commands.ImportWords.Handle(ctx, cmd); err == nil {
			return toImported(imported), nil, nil
		}
	}
	refused, err = refuse(ctx, err)
	return done, refused, err
}
