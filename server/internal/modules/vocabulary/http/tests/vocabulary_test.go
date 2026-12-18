package http_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"quizzivy/gen/openapi"
	mediadomain "quizzivy/internal/modules/media/domain"
	"quizzivy/internal/modules/vocabulary/application"
	"quizzivy/internal/modules/vocabulary/domain"
	vocabularyhttp "quizzivy/internal/modules/vocabulary/http"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/paging"
)

var teacher, listID, wordID = uuid.New(), uuid.New(), uuid.New()

type store struct {
	domain.Repository
	fault  error
	fields domain.WordFields
	listed domain.ListFilter
	shown  domain.WordFilter
	sheet  []domain.SheetRow
	rows   []domain.WordRow
}

func (s *store) DeleteList(context.Context, domain.Write, string) error { return s.fault }

func (s *store) UpdateWord(_ context.Context, _ domain.Write, id string, fields domain.WordFields) (domain.Word, error) {
	s.fields = fields
	return domain.Word{ID: id, WordText: domain.WordText{Term: "x"}}, s.fault
}

func (s *store) Lists(_ context.Context, filter domain.ListFilter) ([]domain.ListCard, paging.Page, error) {
	s.listed = filter
	return nil, paging.Page{Number: 1, Size: 24}, nil
}

func (s *store) Words(_ context.Context, _ access.Scope, filter domain.WordFilter) ([]domain.WordRow, paging.Page, error) {
	s.shown = filter
	return s.rows, paging.Page{Number: 1, Size: 50}, nil
}

func (s *store) Classes(context.Context, access.Scope, string, time.Time) ([]domain.ClassProgress, error) {
	half := 50
	return []domain.ClassProgress{{Class: domain.Use{ID: uuid.NewString(), Name: "Lớp A"}, NewWordsPerDay: 10, Students: 4, KnownPercent: &half}}, nil
}

func (s *store) ImportWords(_ context.Context, _ domain.Write, id string, sheet []domain.SheetRow, _ bool) (domain.Imported, error) {
	s.sheet = sheet
	return domain.Imported{ListID: id}, s.fault
}

var recording, gone = uuid.New(), uuid.New()

type library struct{ fault error }

func (l library) Get(_ context.Context, id string) (mediadomain.Asset, error) {
	if l.fault != nil {
		return mediadomain.Asset{}, l.fault
	}
	if id != recording.String() {
		return mediadomain.Asset{}, mediadomain.ErrNotFound
	}
	return mediadomain.Asset{ID: id, OriginalFilename: "customs.mp3"}, nil
}

func (library) SignedURL(_ context.Context, asset mediadomain.Asset) (string, error) {
	return "https://files.example/" + asset.ID, nil
}

func serving(s *store) vocabularyhttp.Vocabulary {
	return vocabularyhttp.NewVocabulary(application.New(s), library{})
}

func calledWith(t *testing.T, keys ...access.Key) context.Context {
	t.Helper()
	var ctx context.Context
	principal := httpx.Principal{UserID: teacher.String(), Access: access.Principal{UserID: teacher.String(), Permissions: access.NewSet(keys...)}}
	handler := httpx.RequireAuth(nil, func(string) (httpx.Principal, error) { return principal, nil })(
		nethttp.HandlerFunc(func(_ nethttp.ResponseWriter, r *nethttp.Request) { ctx = r.Context() }))
	request := httptest.NewRequest(nethttp.MethodGet, "/", nil)
	request.Header.Set("Authorization", "Bearer x")
	handler.ServeHTTP(httptest.NewRecorder(), request)
	if ctx == nil {
		t.Fatal("the request was not let in")
	}
	return ctx
}

type visited struct {
	status int
	body   struct {
		Error struct {
			Code    string
			Details map[string]any
		}
	}
	raw string
}

func visit(t *testing.T, err error, write func(nethttp.ResponseWriter) error) visited {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err := write(w); err != nil {
		t.Fatal(err)
	}
	got := visited{status: w.Code, raw: w.Body.String()}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &got.body); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

func TestEveryRefusalHasItsAnswer(t *testing.T) {
	for _, c := range []struct {
		fault  error
		status int
		code   string
	}{
		{domain.ErrListNotFound, 404, "NOT_FOUND"},
		{domain.ErrWordNotFound, 404, "NOT_FOUND"},
		{domain.ErrClassNotFound, 404, "NOT_FOUND"},
		{domain.ErrLessonNotFound, 404, "NOT_FOUND"},
		{domain.ErrClassArchived, 409, "CLASS_ARCHIVED"},
		{domain.ErrReadOnly, 403, "SHARE_READ_ONLY"},
		{domain.ErrOwnerOnly, 403, "SHARE_OWNER_ONLY"},
		{domain.ErrWordExists, 409, "WORD_EXISTS"},
		{domain.ErrListFull, 422, "WORD_LIST_FULL"},
		{domain.ErrRecordingNotFound, 400, "VALIDATION_FAILED"},
		{nil, 204, ""},
	} {
		response, err := serving(&store{fault: c.fault}).DeleteWordList(calledWith(t), openapi.DeleteWordListRequestObject{Id: listID})
		if got := visit(t, err, response.VisitDeleteWordListResponse); got.status != c.status || got.body.Error.Code != c.code {
			t.Errorf("%v answers %d %s, want %d %s", c.fault, got.status, got.body.Error.Code, c.status, c.code)
		}
	}

	used := &domain.InUseError{Classes: []domain.Use{{ID: uuid.NewString(), Name: "Lớp A"}}, Others: 2}
	response, err := serving(&store{fault: used}).DeleteWordList(calledWith(t), openapi.DeleteWordListRequestObject{Id: listID})
	got := visit(t, err, response.VisitDeleteWordListResponse)
	classes, _ := got.body.Error.Details["classes"].([]any)
	lessons, _ := got.body.Error.Details["lessons"].([]any)
	if got.status != 409 || got.body.Error.Code != "WORD_LIST_IN_USE" || len(classes) != 1 || lessons == nil || len(lessons) != 0 || got.body.Error.Details["others"] != 2.0 {
		t.Errorf("a list in use answers %s", got.raw)
	}

	if response, err := serving(&store{fault: errors.New("down")}).DeleteWordList(calledWith(t), openapi.DeleteWordListRequestObject{Id: listID}); err == nil {
		t.Errorf("an unexpected fault answers %v", response)
	}
	if _, err := vocabularyhttp.NewVocabulary(nil, nil).GetWordList(calledWith(t), openapi.GetWordListRequestObject{}); !errors.Is(err, httpx.ErrNotImplemented) {
		t.Errorf("without the module: %v", err)
	}
}

func TestAPatchTellsAClearedFieldFromOneNotSent(t *testing.T) {
	s := &store{}
	patch := func(raw string) visited {
		t.Helper()
		var body openapi.UpdateWordJSONRequestBody
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatal(err)
		}
		response, err := serving(s).UpdateWord(calledWith(t), openapi.UpdateWordRequestObject{Id: wordID, Body: &body})
		return visit(t, err, response.VisitUpdateWordResponse)
	}
	if got := patch(`{"meaning": null, "example": "Platform 9"}`); got.status != 200 || s.fields.Term != nil || s.fields.PartOfSpeech != nil ||
		s.fields.AudioAssetID != nil || s.fields.Meaning == nil || *s.fields.Meaning != "" || *s.fields.Example != "Platform 9" {
		t.Errorf("answers %d with the fields %+v", got.status, s.fields)
	}
	if got := patch(`{"audioAssetId": "not-an-id"}`); got.status != 400 || got.body.Error.Details["audioAssetId"] == nil {
		t.Errorf("a malformed file id answers %s", got.raw)
	}
}

func TestAWordsRecordingIsAFileToPlay(t *testing.T) {
	s := &store{rows: []domain.WordRow{
		{Word: domain.Word{ID: uuid.NewString(), AudioAssetID: recording.String()}},
		{Word: domain.Word{ID: uuid.NewString(), AudioAssetID: gone.String()}},
		{Word: domain.Word{ID: uuid.NewString()}},
	}}
	request := openapi.ListWordsRequestObject{Id: listID}
	response, err := serving(s).ListWords(calledWith(t), request)
	if err != nil {
		t.Fatal(err)
	}
	items := response.(openapi.ListWords200JSONResponse).Items
	if items[0].Audio == nil || items[0].Audio.Url != "https://files.example/"+recording.String() || items[0].Audio.OriginalFilename != "customs.mp3" {
		t.Errorf("the recording is %+v", items[0].Audio)
	}
	if items[1].Audio != nil || items[1].AudioAssetId == nil {
		t.Errorf("a file that is gone answers %+v beside %v", items[1].Audio, items[1].AudioAssetId)
	}
	if items[2].Audio != nil || items[2].AudioAssetId != nil {
		t.Errorf("a word without a recording has %+v", items[2].Audio)
	}
	down := vocabularyhttp.NewVocabulary(application.New(s), library{fault: errors.New("down")})
	if _, err := down.ListWords(calledWith(t), request); err == nil {
		t.Error("a library that cannot be read answers as if there were no file")
	}
}

func TestStudentsFiguresNeedTheirPermission(t *testing.T) {
	s := &store{}
	band := openapi.WordBand("hard")
	for _, c := range []struct {
		keys   []access.Key
		status int
		shows  bool
	}{{nil, 403, false}, {[]access.Key{access.PeopleStudentsRead}, 200, true}} {
		ctx := calledWith(t, c.keys...)
		words, err := serving(s).ListWords(ctx, openapi.ListWordsRequestObject{Id: listID, Params: openapi.ListWordsParams{Band: &band}})
		if got := visit(t, err, words.VisitListWordsResponse); got.status != c.status || s.shown.Figures != c.shows {
			t.Errorf("with %v the band answers %d, figures %v", c.keys, got.status, s.shown.Figures)
		}
		if _, err := serving(s).ListWordLists(ctx, openapi.ListWordListsRequestObject{}); err != nil || s.listed.Figures != c.shows || s.listed.UserID != teacher.String() {
			t.Errorf("with %v the lists are read by %+v, %v", c.keys, s.listed, err)
		}
		classes, err := serving(s).ListWordListClasses(ctx, openapi.ListWordListClassesRequestObject{Id: listID})
		got := visit(t, err, classes.VisitListWordListClassesResponse)
		for _, field := range []string{`"students":null`, `"practisedThisWeek":null`, `"knownPercent":null`} {
			if strings.Contains(got.raw, field) == c.shows {
				t.Errorf("with %v the classes are %s", c.keys, got.raw)
			}
		}
	}
}

func TestAWordNamedTwiceIsRefused(t *testing.T) {
	response, err := serving(&store{}).BulkWords(calledWith(t), openapi.BulkWordsRequestObject{Id: listID, Body: &openapi.BulkWordsJSONRequestBody{
		Action: "delete", WordIds: []openapi.Uuid{wordID, wordID},
	}})
	if got := visit(t, err, response.VisitBulkWordsResponse); got.status != 400 || got.body.Error.Details["wordIds"] == nil {
		t.Errorf("answers %s", got.raw)
	}
}

func form(t *testing.T, parts ...[2]string) []byte {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.SetBoundary("boundary"); err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		out, err := w.CreateFormField(part[0])
		if err == nil {
			_, err = io.WriteString(out, part[1])
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}

func zipBomb(t *testing.T) string {
	t.Helper()
	real, err := zip.NewReader(bytes.NewReader(workbook(t, []string{"x"})), int64(len(workbook(t, []string{"x"}))))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, file := range real.File {
		part, err := w.Create(file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(file.Name, "xl/worksheets/") {
			if _, err := io.CopyN(part, spaces{}, 100<<20); err != nil {
				t.Fatal(err)
			}
			continue
		}
		in, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(part, in); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if out.Len() > vocabularyhttp.MaxImportBytes {
		t.Fatalf("the bomb is %d bytes, too large to reach the reader", out.Len())
	}
	return out.String()
}

type spaces struct{}

func (spaces) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

func TestAnImportFormIsReadOrRefused(t *testing.T) {
	yes, no := [2]string{"firstRowIsHeader", "true"}, [2]string{"preview", "false"}
	for name, c := range map[string]struct {
		parts  [][2]string
		status int
		code   string
	}{
		"a pasted text":            {[][2]string{yes, no, {"text", "Từ\tLoại\nplatform\tnoun"}}, 200, ""},
		"a file":                   {[][2]string{yes, no, {"file", "Từ,Loại\nplatform,noun"}}, 200, ""},
		"both":                     {[][2]string{yes, no, {"text", "a"}, {"file", "a"}}, 400, "VALIDATION_FAILED"},
		"neither":                  {[][2]string{yes, no}, 400, "VALIDATION_FAILED"},
		"the text twice":           {[][2]string{yes, no, {"text", "a"}, {"text", "b"}}, 400, "VALIDATION_FAILED"},
		"no preview flag":          {[][2]string{yes, {"text", "a"}}, 400, "VALIDATION_FAILED"},
		"a flag that is not one":   {[][2]string{{"firstRowIsHeader", "1"}, no, {"text", "a"}}, 400, "VALIDATION_FAILED"},
		"a text that is too long":  {[][2]string{yes, no, {"text", strings.Repeat("ê", vocabularyhttp.MaxImportText+1)}}, 400, "VALIDATION_FAILED"},
		"a header alone":           {[][2]string{yes, no, {"text", "Từ"}}, 422, "WORD_IMPORT_EMPTY"},
		"more than 2,000 rows":     {[][2]string{yes, no, {"text", strings.Repeat("a\n", 2002)}}, 422, "WORD_IMPORT_TOO_MANY_ROWS"},
		"a file that is not UTF-8": {[][2]string{yes, no, {"file", "T\xeb\nx"}}, 422, "CSV_NOT_UTF8"},
		"a broken workbook":        {[][2]string{yes, no, {"file", "PK\x03\x04"}}, 422, "WORD_IMPORT_FILE_UNREADABLE"},
		"a workbook that unpacks to far more than it is": {[][2]string{yes, no, {"file", zipBomb(t)}}, 422, "WORD_IMPORT_FILE_UNREADABLE"},
		"a file over the limit":                          {[][2]string{yes, no, {"file", strings.Repeat("a", vocabularyhttp.MaxImportBytes+1)}}, 413, "WORD_IMPORT_TOO_LARGE"},
		"a body over the limit":                          {[][2]string{yes, no, {"file", strings.Repeat("a", 3<<20)}}, 413, "WORD_IMPORT_TOO_LARGE"},
	} {
		s := &store{}
		body := nethttp.MaxBytesReader(httptest.NewRecorder(), io.NopCloser(bytes.NewReader(form(t, c.parts...))), 2<<20+16<<10)
		response, err := serving(s).ImportWords(calledWith(t), openapi.ImportWordsRequestObject{Id: listID, Body: multipart.NewReader(body, "boundary")})
		got := visit(t, err, response.VisitImportWordsResponse)
		if got.status != c.status || got.body.Error.Code != c.code {
			t.Errorf("%s answers %d %s, want %d %s", name, got.status, got.body.Error.Code, c.status, c.code)
		}
		if c.status == 200 && told(s.sheet) != "2:platform/noun" {
			t.Errorf("%s is read as %s", name, told(s.sheet))
		}
	}
}
