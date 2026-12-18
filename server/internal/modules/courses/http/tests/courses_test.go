package http_test

import (
	"context"
	"encoding/json"
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/courses/application"
	"quizzivy/internal/modules/courses/domain"
	courseshttp "quizzivy/internal/modules/courses/http"
	mediadomain "quizzivy/internal/modules/media/domain"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/paging"
)

var teacher, courseID, unitID, lessonID, video, image = uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()

type store struct {
	domain.Repository
	fault  error
	listed domain.CourseFilter
	fields domain.CourseFields
	unit   domain.Unit
	change domain.LessonChange
	course domain.Course
	lesson domain.Lesson
}

func (s *store) Courses(_ context.Context, filter domain.CourseFilter) ([]domain.CourseCard, domain.Counts, paging.Page, error) {
	s.listed = filter
	return []domain.CourseCard{{Course: s.course}}, domain.Counts{All: 1, Draft: 1}, paging.Page{Number: 1, Size: 24, Total: 1}, nil
}

func (s *store) Course(context.Context, access.Scope, string) (domain.Course, error) {
	return s.course, s.fault
}

func (s *store) UpdateCourse(_ context.Context, _ domain.Write, _ string, fields domain.CourseFields) (domain.Course, error) {
	s.fields = fields
	return s.course, s.fault
}

func (s *store) DeleteCourse(context.Context, domain.Write, string) error { return s.fault }

func (s *store) AddUnit(_ context.Context, _ domain.Write, _ string, unit domain.Unit) (domain.Unit, error) {
	s.unit = unit
	unit.ID = unitID.String()
	return unit, s.fault
}

func (s *store) Lesson(context.Context, access.Scope, string) (domain.Lesson, error) {
	return s.lesson, s.fault
}

func (s *store) UpdateLesson(_ context.Context, _ domain.Write, _ string, change domain.LessonChange) (domain.Lesson, error) {
	s.change = change
	return s.lesson, s.fault
}

type library struct{}

func (library) Kinds(_ context.Context, _ access.Scope, ids []string) (map[string]string, error) {
	kinds := map[string]string{}
	for _, id := range ids {
		kinds[id] = map[string]string{video.String(): "video", image.String(): "image"}[id]
	}
	return kinds, nil
}

func (library) Get(_ context.Context, id string) (mediadomain.Asset, error) {
	if id != video.String() && id != image.String() {
		return mediadomain.Asset{}, mediadomain.ErrNotFound
	}
	return mediadomain.Asset{ID: id, OriginalFilename: "a"}, nil
}

func (library) SignedURL(_ context.Context, asset mediadomain.Asset) (string, error) {
	return "https://files.example/" + asset.ID, nil
}

func serve(s *store) courseshttp.Courses {
	return courseshttp.NewCourses(application.New(s, library{}), library{})
}

func as(t *testing.T, permissions ...access.Key) context.Context {
	t.Helper()
	var ctx context.Context
	principal := httpx.Principal{UserID: teacher.String(), Access: access.Principal{
		UserID: teacher.String(), Permissions: access.NewSet(append(permissions, access.ContentTestsWrite)...),
	}}
	handler := httpx.RequireAuth(nil, func(string) (httpx.Principal, error) { return principal, nil })(
		nethttp.HandlerFunc(func(_ nethttp.ResponseWriter, r *nethttp.Request) { ctx = r.Context() }))
	request := httptest.NewRequest(nethttp.MethodGet, "/", nil)
	request.Header.Set("Authorization", "Bearer x")
	handler.ServeHTTP(httptest.NewRecorder(), request)
	if ctx == nil {
		t.Fatal("the caller was not signed in")
	}
	return ctx
}

type visitor func(nethttp.ResponseWriter) error

func written(t *testing.T, visit visitor) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := visit(rec); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, out
}

func TestTheOutlineSaysWhatEachLessonLacksAndTakes(t *testing.T) {
	s := &store{course: domain.Course{ID: courseID.String(), OwnerID: teacher.String(), Title: "Khoá", Status: domain.Draft, Access: domain.AccessOwner, Units: []domain.Unit{
		{ID: unitID.String(), Title: "Một", Rule: domain.ReleaseOnDate, ReleaseOn: domain.Date{Year: 2027, Month: time.January, Day: 4}, Lessons: []domain.Lesson{
			{ID: lessonID.String(), Kind: domain.Reading, Title: "a", Status: domain.Draft},
			{ID: lessonID.String(), Kind: domain.Video, Title: "b", Status: domain.Published, Whole: true, MediaMS: 61_000},
			{ID: lessonID.String(), Kind: domain.Flashcards, Title: "c", Status: domain.Draft, Whole: true, Minutes: 9, WordList: &domain.Held{ID: uuid.NewString(), Count: 12}},
			{ID: lessonID.String(), Kind: domain.Test, Title: "d", Status: domain.Draft, Whole: true, Test: &domain.Held{ID: uuid.NewString(), Count: 30}},
		}},
		{ID: unitID.String(), Title: "Hai", Rule: domain.ReleaseOpen},
	}}}
	answer, err := serve(s).GetCourse(as(t), openapi.GetCourseRequestObject{Id: courseID})
	if err != nil {
		t.Fatal(err)
	}
	status, body := written(t, answer.VisitGetCourseResponse)
	units := body["units"].([]any)
	first, second := units[0].(map[string]any), units[1].(map[string]any)
	if status != 200 || first["releaseOn"] != "2027-01-04" || second["releaseOn"] != nil || len(second["lessons"].([]any)) != 0 {
		t.Errorf("%d, units %v", status, units)
	}
	for i, want := range []map[string]any{
		{"missing": "body", "minutes": nil}, {"missing": nil, "minutes": 2.0}, {"minutes": 9.0, "wordCount": 12.0}, {"questionCount": 30.0, "minutes": nil},
	} {
		row := first["lessons"].([]any)[i].(map[string]any)
		for field, value := range want {
			if row[field] != value {
				t.Errorf("lesson %d: %s = %v, want %v", i, field, row[field], value)
			}
		}
	}
}

func TestALessonShowsItsFilesSigned(t *testing.T) {
	body := `{"format":"semantic_v1","blocks":[{"type":"image","assetId":"` + image.String() + `","alt":"Ga"},{"type":"image","assetId":"` + uuid.NewString() + `","alt":"Mất"}]}`
	s := &store{lesson: domain.Lesson{ID: lessonID.String(), Kind: domain.Video, Title: "b", Status: domain.Draft, Whole: true, Minutes: 5, MediaID: video.String(), MediaMS: 61_000,
		Body: []byte(body), Course: domain.Ref{ID: courseID.String(), Name: "Khoá"}, Unit: domain.Ref{ID: unitID.String(), Name: "Một"}, Access: domain.AccessOwner}}
	answer, err := serve(s).GetCourseLesson(as(t), openapi.GetCourseLessonRequestObject{Id: lessonID})
	if err != nil {
		t.Fatal(err)
	}
	_, out := written(t, answer.VisitGetCourseLessonResponse)
	shown := out["contentAssets"].([]any)
	if out["media"].(map[string]any)["url"] != "https://files.example/"+video.String() || len(shown) != 1 || shown[0].(map[string]any)["id"] != image.String() {
		t.Errorf("media %v, shown %v", out["media"], shown)
	}
	if out["minutes"] != 5.0 || out["estimatedMinutes"] != 2.0 || out["wordList"] != nil || out["body"].(map[string]any)["format"] != "semantic_v1" {
		t.Errorf("the lesson is %v", out)
	}

	s.lesson = domain.Lesson{ID: lessonID.String(), Kind: domain.Reading, Course: s.lesson.Course, Unit: s.lesson.Unit}
	answer, err = serve(s).GetCourseLesson(as(t), openapi.GetCourseLessonRequestObject{Id: lessonID})
	if err != nil {
		t.Fatal(err)
	}
	if _, empty := written(t, answer.VisitGetCourseLessonResponse); empty["body"] != nil || empty["media"] != nil || empty["missing"] != "body" {
		t.Errorf("an empty lesson is %v", empty)
	}
}

func TestAnAbsentFieldIsLeftAndANullOneRemoved(t *testing.T) {
	s := &store{}
	patch := func(raw string) (int, domain.LessonChange) {
		t.Helper()
		s.change = domain.LessonChange{}
		var body openapi.UpdateCourseLessonJSONRequestBody
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatal(err)
		}
		answer, err := serve(s).UpdateCourseLesson(as(t), openapi.UpdateCourseLessonRequestObject{Id: lessonID, Body: &body})
		if err != nil {
			t.Fatal(err)
		}
		status, _ := written(t, answer.VisitUpdateCourseLessonResponse)
		return status, s.change
	}
	if status, got := patch(`{"title":"Mới"}`); status != 200 || *got.Title != "Mới" || got.Body != nil || got.Minutes != nil || got.MediaID != nil || got.WordListID != nil || got.TestID != nil || got.UnitID != nil {
		t.Errorf("%d, a new title alone is %+v", status, got)
	}
	_, got := patch(`{"body":null,"minutes":null,"mediaAssetId":null,"wordListId":null,"testId":null}`)
	if got.Body == nil || len(*got.Body) != 0 || got.Minutes == nil || *got.Minutes != 0 || got.MediaID == nil || *got.MediaID != "" ||
		got.WordListID == nil || *got.WordListID != "" || got.TestID == nil || *got.TestID != "" {
		t.Errorf("every null is %+v", got)
	}
	if _, got := patch(`{"mediaAssetId":"` + strings.ToUpper(video.String()) + `","minutes":12}`); *got.MediaID != video.String() || *got.Minutes != 12 {
		t.Errorf("a file and a length are %+v", got)
	}
	for _, raw := range []string{`{"minutes":0}`, `{"minutes":"5"}`, `{"mediaAssetId":"x"}`, `{"testId":7}`} {
		if status, _ := patch(raw); status != 400 {
			t.Errorf("%s is answered %d, want 400", raw, status)
		}
	}

	var course openapi.UpdateCourseJSONRequestBody
	if err := json.Unmarshal([]byte(`{"level":null}`), &course); err != nil {
		t.Fatal(err)
	}
	if _, err := serve(s).UpdateCourse(as(t), openapi.UpdateCourseRequestObject{Id: courseID, Body: &course}); err != nil {
		t.Fatal(err)
	}
	if s.fields.Level == nil || *s.fields.Level != "" || s.fields.Description != nil || s.fields.Title != nil {
		t.Errorf("removing the level is %+v", s.fields)
	}
}

func TestAUnitIsAddedWithItsDate(t *testing.T) {
	s := &store{}
	day := openapi_types.Date{Time: time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)}
	answer, err := serve(s).AddCourseUnit(as(t), openapi.AddCourseUnitRequestObject{Id: courseID, Body: &openapi.AddCourseUnitJSONRequestBody{
		Title: "Một", ReleaseRule: "on_date", ReleaseOn: &day,
	}})
	if err != nil {
		t.Fatal(err)
	}
	status, body := written(t, answer.VisitAddCourseUnitResponse)
	if status != 201 || body["releaseOn"] != "2027-01-04" || len(body["lessons"].([]any)) != 0 || s.unit.Rule != domain.ReleaseOnDate {
		t.Errorf("%d %v", status, body)
	}
}

func TestTheListCarriesFiguresOnlyForWhoMayReadStudents(t *testing.T) {
	s := &store{course: domain.Course{ID: courseID.String(), OwnerID: teacher.String(), Status: domain.Draft}}
	for _, c := range []struct {
		ctx  context.Context
		want bool
	}{{as(t), false}, {as(t, access.PeopleStudentsRead), true}} {
		answer, err := serve(s).ListCourses(c.ctx, openapi.ListCoursesRequestObject{})
		if err != nil {
			t.Fatal(err)
		}
		status, body := written(t, answer.VisitListCoursesResponse)
		if status != 200 || s.listed.Figures != c.want || s.listed.UserID != teacher.String() {
			t.Errorf("%d, listed %+v, want figures %v", status, s.listed, c.want)
		}
		if item := body["items"].([]any)[0].(map[string]any); item["averageCompletion"] != nil || item["classes"] == nil || body["counts"].(map[string]any)["draft"] != 1.0 {
			t.Errorf("the page is %v", body)
		}
	}
}

func TestEachRefusalIsAnsweredWithItsCodeAndDetails(t *testing.T) {
	class := uuid.NewString()
	for _, c := range []struct {
		fault   error
		status  int
		code    string
		details string
	}{
		{domain.ErrCourseNotFound, 404, "NOT_FOUND", `null`},
		{domain.ErrLessonNotFound, 404, "NOT_FOUND", `null`},
		{domain.ErrReadOnly, 403, "SHARE_READ_ONLY", `null`},
		{domain.ErrOwnerOnly, 403, "SHARE_OWNER_ONLY", `null`},
		{domain.ErrTestNotPublished, 409, "TEST_NOT_PUBLISHED", `null`},
		{domain.ErrNoLesson, 422, "COURSE_HAS_NO_LESSON", `null`},
		{domain.ErrOutlineMismatch, 422, "OUTLINE_MISMATCH", `null`},
		{&domain.AssignedError{Classes: []domain.Ref{{ID: class, Name: "Lớp A"}}, Others: 2}, 409, "COURSE_ASSIGNED", `{"classes":[{"id":"` + class + `","name":"Lớp A"}],"others":2}`},
		{&domain.AssignedError{Others: 1}, 409, "COURSE_ASSIGNED", `{"classes":[],"others":1}`},
		{&domain.FullError{Limit: domain.LimitUnits}, 409, "COURSE_FULL", `{"limit":"units"}`},
		{&domain.IncompleteError{Missing: domain.MissingMedia}, 422, "LESSON_INCOMPLETE", `{"missing":"media"}`},
		{&domain.NotOwnedError{Field: "testId"}, 422, "LESSON_REFERENCE_NOT_OWNED", `{"field":"testId"}`},
		{domain.FileNotFound("mediaAssetId"), 400, "VALIDATION_FAILED", ""},
	} {
		answer, err := serve(&store{fault: c.fault}).UpdateCourseLesson(as(t), openapi.UpdateCourseLessonRequestObject{Id: lessonID, Body: &openapi.UpdateCourseLessonJSONRequestBody{}})
		if err != nil {
			t.Errorf("%v: %v", c.fault, err)
			continue
		}
		status, body := written(t, answer.VisitUpdateCourseLessonResponse)
		refusal := body["error"].(map[string]any)
		details, _ := json.Marshal(refusal["details"])
		if status != c.status || refusal["code"] != c.code || (c.details != "" && string(details) != c.details) || refusal["message"] == "" {
			t.Errorf("%v is answered %d %v", c.fault, status, body)
		}
	}
	broken := errors.New("broken")
	if _, err := serve(&store{fault: broken}).DeleteCourse(as(t), openapi.DeleteCourseRequestObject{Id: courseID}); !errors.Is(err, broken) {
		t.Errorf("a fault is answered as %v", err)
	}
}
