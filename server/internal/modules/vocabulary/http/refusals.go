package http

import (
	"context"
	"encoding/json"
	"errors"
	nethttp "net/http"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/platform/tabular"
)

var (
	errTooLarge = errors.New("vocabulary: the import is too large")
	errForm     = errors.New("vocabulary: the import form cannot be read")
	errFigures  = errors.New("vocabulary: the caller may not read students' figures")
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

func (r *refusal) VisitCreateWordListResponse(w nethttp.ResponseWriter) error      { return r.write(w) }
func (r *refusal) VisitGetWordListResponse(w nethttp.ResponseWriter) error         { return r.write(w) }
func (r *refusal) VisitUpdateWordListResponse(w nethttp.ResponseWriter) error      { return r.write(w) }
func (r *refusal) VisitDeleteWordListResponse(w nethttp.ResponseWriter) error      { return r.write(w) }
func (r *refusal) VisitCopyWordListResponse(w nethttp.ResponseWriter) error        { return r.write(w) }
func (r *refusal) VisitImportNewWordListResponse(w nethttp.ResponseWriter) error   { return r.write(w) }
func (r *refusal) VisitImportWordsResponse(w nethttp.ResponseWriter) error         { return r.write(w) }
func (r *refusal) VisitListWordsResponse(w nethttp.ResponseWriter) error           { return r.write(w) }
func (r *refusal) VisitAddWordResponse(w nethttp.ResponseWriter) error             { return r.write(w) }
func (r *refusal) VisitUpdateWordResponse(w nethttp.ResponseWriter) error          { return r.write(w) }
func (r *refusal) VisitDeleteWordResponse(w nethttp.ResponseWriter) error          { return r.write(w) }
func (r *refusal) VisitBulkWordsResponse(w nethttp.ResponseWriter) error           { return r.write(w) }
func (r *refusal) VisitGetWordListStatsResponse(w nethttp.ResponseWriter) error    { return r.write(w) }
func (r *refusal) VisitListWordListClassesResponse(w nethttp.ResponseWriter) error { return r.write(w) }
func (r *refusal) VisitListWordListStudentsResponse(w nethttp.ResponseWriter) error {
	return r.write(w)
}
func (r *refusal) VisitAddWordListClassesResponse(w nethttp.ResponseWriter) error  { return r.write(w) }
func (r *refusal) VisitUpdateWordListClassResponse(w nethttp.ResponseWriter) error { return r.write(w) }
func (r *refusal) VisitRemoveWordListClassResponse(w nethttp.ResponseWriter) error { return r.write(w) }
func (r *refusal) VisitGetFlashcardSessionResponse(w nethttp.ResponseWriter) error { return r.write(w) }
func (r *refusal) VisitReviewFlashcardResponse(w nethttp.ResponseWriter) error     { return r.write(w) }

type answer struct {
	err     error
	status  int
	code    openapi.ErrorCode
	message string
}

func answers(ctx context.Context) []answer {
	return []answer{
		{domain.ErrListNotFound, 404, openapi.NOTFOUND, httpx.Text(ctx, "Không tìm thấy danh sách từ.", "The word list was not found.")},
		{domain.ErrWordNotFound, 404, openapi.NOTFOUND, httpx.Text(ctx, "Không tìm thấy từ.", "The word was not found.")},
		{domain.ErrClassNotFound, 404, openapi.NOTFOUND, httpx.Text(ctx, "Không tìm thấy lớp này trong các lớp của bạn.", "No such class is among yours.")},
		{domain.ErrLessonNotFound, 404, openapi.NOTFOUND, httpx.Text(ctx, "Không tìm thấy bài học.", "The lesson was not found.")},
		{domain.ErrClassArchived, 409, openapi.CLASSARCHIVED, httpx.Text(ctx, "Lớp đã được lưu trữ. Hãy khôi phục lớp trước khi giao danh sách từ.", "The class is archived. Restore it before giving it a word list.")},
		{domain.ErrReadOnly, 403, openapi.SHAREREADONLY, httpx.Text(ctx, "Bạn chỉ có quyền dùng danh sách từ này, không được sửa.", "You can use this word list but not change it.")},
		{domain.ErrOwnerOnly, 403, openapi.SHAREOWNERONLY, httpx.Text(ctx, "Chỉ chủ sở hữu danh sách từ mới làm được việc này.", "Only the word list's owner can do this.")},
		{errFigures, 403, openapi.FORBIDDEN, httpx.Text(ctx, "Bạn không có quyền xem tiến độ của học sinh.", "You may not see how students are doing.")},
		{domain.ErrWordExists, 409, openapi.WORDEXISTS, httpx.Text(ctx, "Danh sách đã có từ này.", "The list has this word already.")},
		{domain.ErrListFull, 422, openapi.WORDLISTFULL, httpx.Text(ctx, "Một danh sách chứa tối đa 2.000 từ.", "A list holds at most 2,000 words.")},
		{errForm, 400, openapi.VALIDATIONFAILED, httpx.Text(ctx, "Cần gửi đúng một trong hai: tệp hoặc văn bản, cùng firstRowIsHeader và preview.", "Send exactly one of a file and a text, with firstRowIsHeader and preview.")},
		{errTooLarge, 413, openapi.WORDIMPORTTOOLARGE, httpx.Text(ctx, "Tệp lớn hơn 2 MB. Hãy chia thành nhiều tệp nhỏ hơn.", "The file is larger than 2 MB. Split it into smaller ones.")},
		{tabular.ErrTooLarge, 413, openapi.WORDIMPORTTOOLARGE, httpx.Text(ctx, "Tệp lớn hơn 2 MB. Hãy chia thành nhiều tệp nhỏ hơn.", "The file is larger than 2 MB. Split it into smaller ones.")},
		{ErrNoRows, 422, openapi.WORDIMPORTEMPTY, httpx.Text(ctx, "Không có dòng nào để nhập.", "There is no row to import.")},
		{tabular.ErrTooManyRows, 422, openapi.WORDIMPORTTOOMANYROWS, httpx.Text(ctx, "Có hơn 2.000 dòng. Hãy chia thành nhiều lần nhập.", "There are more than 2,000 rows. Split them into several imports.")},
		{tabular.ErrNotUTF8, 422, openapi.CSVNOTUTF8, httpx.Text(ctx, `Tệp CSV không dùng mã hoá UTF-8. Hãy lưu lại thành "CSV UTF-8" rồi tải lên.`, `The CSV file is not UTF-8. Save it as "CSV UTF-8" and upload it again.`)},
		{tabular.ErrMacros, 422, openapi.XLSXMACROS, httpx.Text(ctx, "Bảng tính có macro nên không nhập được. Hãy lưu thành .xlsx không macro hoặc CSV UTF-8 rồi tải lên.", "The workbook contains macros, so it cannot be imported. Save it as an .xlsx without macros or as CSV UTF-8 and upload that.")},
		{tabular.ErrEncrypted, 422, openapi.XLSXENCRYPTED, httpx.Text(ctx, "Bảng tính được bảo vệ bằng mật khẩu. Hãy gỡ mật khẩu hoặc lưu thành CSV UTF-8 rồi tải lên.", "The workbook is protected by a password. Remove the password, or save the sheet as CSV UTF-8 and upload that.")},
	}
}

var unreadable = []error{
	tabular.ErrFormat, tabular.ErrTooManyEntries, tabular.ErrExpandedTooLarge, tabular.ErrSheetTooLarge, tabular.ErrPartTooLarge,
	tabular.ErrTooManyColumns, tabular.ErrTooManySheets,
}

func refuse(ctx context.Context, err error) (*refusal, error) {
	var invalid *domain.ValidationError
	if errors.As(err, &invalid) {
		return &refusal{nethttp.StatusBadRequest, httpapi.Invalid(ctx, httpx.Text(ctx, "Dữ liệu không hợp lệ.", "The data is not valid."), invalid)}, nil
	}
	if errors.Is(err, domain.ErrRecordingNotFound) {
		return &refusal{nethttp.StatusBadRequest, httpapi.FieldError(ctx, "audioAssetId",
			httpx.Text(ctx, "Không tìm thấy tệp ghi âm này trong kho của bạn.", "No such recording is among your files."))}, nil
	}
	var inUse *domain.InUseError
	if errors.As(err, &inUse) {
		return &refusal{nethttp.StatusConflict, listInUse(ctx, inUse)}, nil
	}
	for _, a := range answers(ctx) {
		if errors.Is(err, a.err) {
			return &refusal{a.status, httpapi.Error(ctx, a.code, a.message)}, nil
		}
	}
	for _, fault := range unreadable {
		if errors.Is(err, fault) {
			return &refusal{nethttp.StatusUnprocessableEntity, httpapi.Error(ctx, openapi.WORDIMPORTFILEUNREADABLE, httpx.Text(ctx,
				"Không đọc được tệp này. Hãy lưu lại thành .xlsx hoặc CSV UTF-8 rồi tải lên.",
				"This file cannot be read. Save it again as .xlsx or CSV UTF-8 and upload that."))}, nil
		}
	}
	return nil, err
}

func listInUse(ctx context.Context, inUse *domain.InUseError) openapi.ErrorResponse {
	return httpapi.ErrorWithDetails(ctx, openapi.WORDLISTINUSE,
		httpx.Text(ctx, "Danh sách đang được lớp học hoặc bài học sử dụng nên chưa xoá được.", "A class or a lesson uses this list, so it cannot be deleted yet."),
		map[string]interface{}{"classes": refs(inUse.Classes), "lessons": refs(inUse.Lessons), "others": inUse.Others})
}

func ref(use domain.Use) openapi.PersonRef {
	return openapi.PersonRef{Id: httpapi.ParseUUID(use.ID), Name: use.Name}
}

func refs(uses []domain.Use) []openapi.PersonRef {
	out := make([]openapi.PersonRef, len(uses))
	for i, use := range uses {
		out[i] = ref(use)
	}
	return out
}
