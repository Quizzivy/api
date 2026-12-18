package http

import (
	"context"
	"encoding/json"
	"errors"
	nethttp "net/http"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
)

type refusal struct {
	status int
	body   openapi.ErrorResponse
}

func (r *refusal) write(w nethttp.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(r.status)
	return json.NewEncoder(w).Encode(r.body)
}

func (r *refusal) VisitCreateCourseResponse(w nethttp.ResponseWriter) error       { return r.write(w) }
func (r *refusal) VisitGetCourseResponse(w nethttp.ResponseWriter) error          { return r.write(w) }
func (r *refusal) VisitUpdateCourseResponse(w nethttp.ResponseWriter) error       { return r.write(w) }
func (r *refusal) VisitDeleteCourseResponse(w nethttp.ResponseWriter) error       { return r.write(w) }
func (r *refusal) VisitPublishCourseResponse(w nethttp.ResponseWriter) error      { return r.write(w) }
func (r *refusal) VisitCopyCourseResponse(w nethttp.ResponseWriter) error         { return r.write(w) }
func (r *refusal) VisitSaveCourseOutlineResponse(w nethttp.ResponseWriter) error  { return r.write(w) }
func (r *refusal) VisitAddCourseUnitResponse(w nethttp.ResponseWriter) error      { return r.write(w) }
func (r *refusal) VisitUpdateCourseUnitResponse(w nethttp.ResponseWriter) error   { return r.write(w) }
func (r *refusal) VisitDeleteCourseUnitResponse(w nethttp.ResponseWriter) error   { return r.write(w) }
func (r *refusal) VisitAddCourseLessonResponse(w nethttp.ResponseWriter) error    { return r.write(w) }
func (r *refusal) VisitGetCourseLessonResponse(w nethttp.ResponseWriter) error    { return r.write(w) }
func (r *refusal) VisitUpdateCourseLessonResponse(w nethttp.ResponseWriter) error { return r.write(w) }
func (r *refusal) VisitDeleteCourseLessonResponse(w nethttp.ResponseWriter) error { return r.write(w) }
func (r *refusal) VisitAddCourseClassesResponse(w nethttp.ResponseWriter) error   { return r.write(w) }
func (r *refusal) VisitUpdateCourseClassResponse(w nethttp.ResponseWriter) error  { return r.write(w) }
func (r *refusal) VisitRemoveCourseClassResponse(w nethttp.ResponseWriter) error  { return r.write(w) }

func (r *refusal) VisitListCourseClassesResponse(w nethttp.ResponseWriter) error  { return r.write(w) }
func (r *refusal) VisitGetCourseProgressResponse(w nethttp.ResponseWriter) error  { return r.write(w) }
func (r *refusal) VisitListCourseStudentsResponse(w nethttp.ResponseWriter) error { return r.write(w) }
func (r *refusal) VisitPreviewCourseResponse(w nethttp.ResponseWriter) error      { return r.write(w) }
func (r *refusal) VisitGetStudentCourseResponse(w nethttp.ResponseWriter) error   { return r.write(w) }
func (r *refusal) VisitGetStudentLessonResponse(w nethttp.ResponseWriter) error   { return r.write(w) }
func (r *refusal) VisitCompleteLessonResponse(w nethttp.ResponseWriter) error     { return r.write(w) }

type answer struct {
	err     error
	status  int
	code    openapi.ErrorCode
	message string
}

func answers(ctx context.Context) []answer {
	return []answer{
		{domain.ErrCourseNotFound, 404, openapi.NOTFOUND, httpx.Text(ctx, "Không tìm thấy khoá học.", "The course was not found.")},
		{domain.ErrUnitNotFound, 404, openapi.NOTFOUND, httpx.Text(ctx, "Không tìm thấy chương.", "The unit was not found.")},
		{domain.ErrLessonNotFound, 404, openapi.NOTFOUND, httpx.Text(ctx, "Không tìm thấy bài học.", "The lesson was not found.")},
		{domain.ErrReadOnly, 403, openapi.SHAREREADONLY, httpx.Text(ctx, "Bạn chỉ có quyền dùng khoá học này, không được sửa.", "You can use this course but not change it.")},
		{domain.ErrOwnerOnly, 403, openapi.SHAREOWNERONLY, httpx.Text(ctx, "Chỉ chủ sở hữu khoá học mới làm được việc này.", "Only the course's owner can do this.")},
		{domain.ErrNoLesson, 422, openapi.COURSEHASNOLESSON, httpx.Text(ctx, "Khoá học cần ít nhất một bài học đã hoàn chỉnh trước khi phát hành.", "The course needs at least one finished lesson before it can be published.")},
		{domain.ErrOutlineMismatch, 422, openapi.OUTLINEMISMATCH, httpx.Text(ctx, "Khoá học vừa thay đổi ở nơi khác. Hãy tải lại trang rồi sắp xếp lại.", "The course has just changed elsewhere. Reload the page and put it in order again.")},
		{domain.ErrCourseNotPublished, 409, openapi.COURSENOTPUBLISHED, httpx.Text(ctx, "Hãy phát hành khoá học trước khi giao cho lớp.", "Publish the course before giving it to a class.")},
		{domain.ErrClassNotFound, 404, openapi.NOTFOUND, httpx.Text(ctx, "Không tìm thấy lớp.", "The class was not found.")},
		{domain.ErrClassArchived, 409, openapi.CLASSARCHIVED, httpx.Text(ctx, "Lớp đã lưu trữ. Hãy khôi phục lớp trước.", "The class is archived. Restore it first.")},
		{domain.ErrTestNotPublished, 409, openapi.TESTNOTPUBLISHED, httpx.Text(ctx, "Đề này chưa được phát hành.", "This test has not been published.")},
	}
}

func refuse(ctx context.Context, err error) (*refusal, error) {
	var invalid *domain.ValidationError
	if errors.As(err, &invalid) {
		return &refusal{nethttp.StatusBadRequest, httpapi.Invalid(ctx, httpx.Text(ctx, "Dữ liệu không hợp lệ.", "The data is not valid."), invalid)}, nil
	}
	if detailed := withDetails(ctx, err); detailed != nil {
		return detailed, nil
	}
	for _, a := range answers(ctx) {
		if errors.Is(err, a.err) {
			return &refusal{a.status, httpapi.Error(ctx, a.code, a.message)}, nil
		}
	}
	return nil, err
}

func withDetails(ctx context.Context, err error) *refusal {
	var taken *domain.AssignedError
	if errors.As(err, &taken) {
		return &refusal{nethttp.StatusConflict, httpapi.ErrorWithDetails(ctx, openapi.COURSEASSIGNED,
			httpx.Text(ctx, "Khoá học đang được giao cho lớp nên chưa xoá được.", "A class has this course, so it cannot be deleted yet."),
			map[string]interface{}{"classes": refs(taken.Classes), "others": taken.Others})}
	}
	var locked *domain.LockedError
	if errors.As(err, &locked) {
		return &refusal{nethttp.StatusConflict, httpapi.ErrorWithDetails(ctx, openapi.LESSONLOCKED,
			httpx.Text(ctx, "Bài học này chưa mở.", "This lesson is not open yet."), lockDetails(locked))}
	}
	var full *domain.FullError
	if errors.As(err, &full) {
		message := httpx.Text(ctx, "Một khoá học có tối đa 500 bài học.", "A course holds at most 500 lessons.")
		if full.Limit == domain.LimitUnits {
			message = httpx.Text(ctx, "Một khoá học có tối đa 60 chương.", "A course holds at most 60 units.")
		}
		return &refusal{nethttp.StatusConflict, httpapi.ErrorWithDetails(ctx, openapi.COURSEFULL, message, map[string]interface{}{"limit": full.Limit})}
	}
	var incomplete *domain.IncompleteError
	if errors.As(err, &incomplete) {
		return &refusal{nethttp.StatusUnprocessableEntity, httpapi.ErrorWithDetails(ctx, openapi.LESSONINCOMPLETE,
			lacks(ctx, incomplete.Missing), map[string]interface{}{"missing": incomplete.Missing})}
	}
	var foreign *domain.NotOwnedError
	if errors.As(err, &foreign) {
		message := httpx.Text(ctx, "Không tìm thấy danh sách từ này trong số của chủ khoá học.", "No such word list is among the course owner's.")
		if foreign.Field == "testId" {
			message = httpx.Text(ctx, "Không tìm thấy đề này trong số của chủ khoá học.", "No such test is among the course owner's.")
		}
		return &refusal{nethttp.StatusUnprocessableEntity, httpapi.ErrorWithDetails(ctx, openapi.LESSONREFERENCENOTOWNED, message,
			map[string]interface{}{"field": foreign.Field})}
	}
	return nil
}

func lockDetails(locked *domain.LockedError) map[string]interface{} {
	return map[string]interface{}{
		"courseId": locked.CourseID, "reason": locked.Reason, "unitNo": locked.UnitNo,
		"lesson": optionalRef(locked.Lesson), "afterUnitNo": positive(locked.AfterUnitNo), "opensOn": apiDay(locked.OpensOn),
	}
}

func lacks(ctx context.Context, missing domain.Missing) string {
	switch missing {
	case domain.MissingMedia:
		return httpx.Text(ctx, "Bài học chưa có tệp nên chưa phát hành được.", "The lesson has no file yet, so it cannot be published.")
	case domain.MissingWordList:
		return httpx.Text(ctx, "Bài học chưa có danh sách từ nên chưa phát hành được.", "The lesson has no word list yet, so it cannot be published.")
	case domain.MissingTest:
		return httpx.Text(ctx, "Bài học chưa có đề nên chưa phát hành được.", "The lesson has no test yet, so it cannot be published.")
	case domain.MissingBody:
	}
	return httpx.Text(ctx, "Bài học chưa có nội dung nên chưa phát hành được.", "The lesson has no text yet, so it cannot be published.")
}

func ref(named domain.Ref) openapi.PersonRef {
	return openapi.PersonRef{Id: httpapi.ParseUUID(named.ID), Name: named.Name}
}

func refs(named []domain.Ref) []openapi.PersonRef {
	out := make([]openapi.PersonRef, len(named))
	for i, one := range named {
		out[i] = ref(one)
	}
	return out
}
