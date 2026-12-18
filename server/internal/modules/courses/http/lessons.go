package http

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	mediahttp "quizzivy/internal/modules/media/http"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/content"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/validation"
)

func positive(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

func missingOf(lesson domain.Lesson) *openapi.LessonMissing {
	if missing := lesson.Missing(); missing != "" {
		return httpapi.Ptr(openapi.LessonMissing(missing))
	}
	return nil
}

func toRow(lesson domain.Lesson) openapi.CourseLessonRow {
	out := openapi.CourseLessonRow{
		Id: httpapi.ParseUUID(lesson.ID), Kind: openapi.LessonKind(lesson.Kind), Title: lesson.Title, Status: openapi.LearnStatus(lesson.Status),
		Minutes: positive(lesson.Minutes), Missing: missingOf(lesson),
	}
	if out.Minutes == nil {
		out.Minutes = positive(lesson.EstimatedMinutes())
	}
	if lesson.WordList != nil {
		out.WordCount = &lesson.WordList.Count
	}
	if lesson.Test != nil {
		out.QuestionCount = &lesson.Test.Count
	}
	return out
}

func (h Courses) toLesson(ctx context.Context, lesson domain.Lesson) (openapi.CourseLesson, error) {
	out := openapi.CourseLesson{
		Id: httpapi.ParseUUID(lesson.ID), Kind: openapi.LessonKind(lesson.Kind), Title: lesson.Title, Status: openapi.LearnStatus(lesson.Status),
		Missing: missingOf(lesson), Minutes: positive(lesson.Minutes), EstimatedMinutes: positive(lesson.EstimatedMinutes()), Body: lesson.Body,
		Course: ref(lesson.Course), Unit: ref(lesson.Unit), Access: openapi.ContentAccess(lesson.Access), UpdatedAt: lesson.UpdatedAt,
	}
	if lesson.WordList != nil {
		out.WordList = &openapi.LessonWordList{Id: httpapi.ParseUUID(lesson.WordList.ID), Name: lesson.WordList.Name, WordCount: lesson.WordList.Count}
	}
	if lesson.Test != nil {
		out.Test = &openapi.LessonTest{Id: httpapi.ParseUUID(lesson.Test.ID), Title: lesson.Test.Name, QuestionCount: lesson.Test.Count}
	}
	if lesson.MediaID != "" {
		media, err := h.signed(ctx, []string{lesson.MediaID})
		if err != nil {
			return out, err
		}
		if len(media) == 1 {
			out.Media = &media[0]
		}
	}
	shown, err := h.shown(ctx, lesson.Body)
	if len(shown) > 0 {
		out.ContentAssets = &shown
	}
	return out, err
}

func (h Courses) shown(ctx context.Context, body []byte) ([]openapi.MediaAsset, error) {
	document, err := content.ParseMaterial(body)
	if err != nil {
		return nil, nil
	}
	ids := make([]string, len(document.Assets()))
	for i, asset := range document.Assets() {
		ids[i] = asset.ID
	}
	return h.signed(ctx, ids)
}

func (h Courses) signed(ctx context.Context, ids []string) ([]openapi.MediaAsset, error) {
	if h.media == nil {
		return nil, nil
	}
	var out []openapi.MediaAsset
	for _, id := range ids {
		asset, err := h.media.Get(ctx, id)
		if err != nil {
			continue
		}
		url, err := h.media.SignedURL(ctx, asset)
		if err != nil {
			return nil, err
		}
		out = append(out, mediahttp.ToAPIMediaAsset(asset, url))
	}
	return out, nil
}

// AddCourseLesson implements POST /teacher/units/{id}/lessons.
func (h Courses) AddCourseLesson(ctx context.Context, request openapi.AddCourseLessonRequestObject) (openapi.AddCourseLessonResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	lesson, err := h.app.Commands.AddLesson.Handle(ctx, command.AddLesson{
		By: actor, UnitID: request.Id.String(), Kind: domain.Kind(request.Body.Kind), Title: request.Body.Title,
	})
	if err != nil {
		return refuse(ctx, err)
	}
	out, err := h.toLesson(ctx, lesson)
	return openapi.AddCourseLesson201JSONResponse(out), err
}

// GetCourseLesson implements GET /teacher/lessons/{id}.
func (h Courses) GetCourseLesson(ctx context.Context, request openapi.GetCourseLessonRequestObject) (openapi.GetCourseLessonResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	lesson, err := h.app.Queries.Lesson.Handle(ctx, query.Lesson{Scope: actor.Scope, ID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	out, err := h.toLesson(ctx, lesson)
	return openapi.GetCourseLesson200JSONResponse(out), err
}

// UpdateCourseLesson implements PATCH /teacher/lessons/{id}.
func (h Courses) UpdateCourseLesson(ctx context.Context, request openapi.UpdateCourseLessonRequestObject) (openapi.UpdateCourseLessonResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	fields, err := lessonFieldsOf(*request.Body)
	if err != nil {
		return refuse(ctx, err)
	}
	lesson, err := h.app.Commands.UpdateLesson.Handle(ctx, command.UpdateLesson{By: actor, ID: request.Id.String(), Fields: fields})
	if err != nil {
		return refuse(ctx, err)
	}
	out, err := h.toLesson(ctx, lesson)
	return openapi.UpdateCourseLesson200JSONResponse(out), err
}

func lessonFieldsOf(body openapi.UpdateCourseLessonJSONRequestBody) (fields domain.LessonFields, err error) {
	fields.Title, fields.Status = body.Title, (*domain.Status)(body.Status)
	if body.UnitId != nil {
		fields.UnitID = httpapi.Ptr(body.UnitId.String())
	}
	if fields.Minutes, err = minutesOf(body.Minutes); err != nil {
		return fields, err
	}
	if len(body.Body) > 0 {
		raw := []byte(body.Body)
		if string(raw) == "null" {
			raw = nil
		}
		fields.Body = &raw
	}
	for _, id := range []struct {
		field string
		raw   json.RawMessage
		to    **string
	}{{"mediaAssetId", body.MediaAssetId, &fields.MediaID}, {"wordListId", body.WordListId, &fields.WordListID}, {"testId", body.TestId, &fields.TestID}} {
		if *id.to, err = clearableID(id.field, id.raw); err != nil {
			return fields, err
		}
	}
	return fields, nil
}

func minutesOf(raw json.RawMessage) (*int, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var minutes *int
	if err := json.Unmarshal(raw, &minutes); err != nil || (minutes != nil && *minutes < 1) {
		return nil, validation.Refuse("minutes", "Thời lượng phải từ 1 đến 240 phút.", "The lesson takes from 1 to 240 minutes.")
	}
	if minutes == nil {
		return new(int), nil
	}
	return minutes, nil
}

func clearable(field string, raw json.RawMessage) (*string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var text *string
	if err := json.Unmarshal(raw, &text); err != nil {
		return nil, validation.Refuse(field, "Giá trị phải là văn bản.", "The value must be text.")
	}
	if text == nil {
		return new(string), nil
	}
	return text, nil
}

func clearableID(field string, raw json.RawMessage) (*string, error) {
	text, err := clearable(field, raw)
	if err != nil || opt.Deref(text) == "" {
		return text, err
	}
	id, err := uuid.Parse(*text)
	if err != nil {
		return nil, validation.Refuse(field, "Mã không hợp lệ.", "The id is not valid.")
	}
	return httpapi.Ptr(id.String()), nil
}

// DeleteCourseLesson implements DELETE /teacher/lessons/{id}.
func (h Courses) DeleteCourseLesson(ctx context.Context, request openapi.DeleteCourseLessonRequestObject) (openapi.DeleteCourseLessonResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.app.Commands.DeleteLesson.Handle(ctx, command.DeleteLesson{By: actor, ID: request.Id.String()}); err != nil {
		return refuse(ctx, err)
	}
	return openapi.DeleteCourseLesson204Response{}, nil
}
