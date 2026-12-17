//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"
)

// TestAPictureIsSentWithAPreviewTheThreadShows is a picture's preview
// through HTTP (DG-234, Quizzivy/web#222): the upload answers its size, the
// thread carries it, and variant=preview signs a JPEG of that size that the
// object store serves as an attachment; a file that is not a picture has
// none, and a variant the contract does not hold is refused.
func TestAPictureIsSentWithAPreviewTheThreadShows(t *testing.T) {
	w := bootWithStorage(t)
	teacher := w.signedIn(w.createStaff("teacher"))
	class := teacher.class("Lớp ảnh " + nonce(t))
	created := teacher.must(http.StatusCreated, http.MethodPost, "/teacher/students", map[string]any{
		"email": "anh-" + nonce(t) + "@example.com", "fullName": "Học viên xem ảnh", "classIds": []string{class},
	})
	studentID := id(created["user"].(map[string]any))
	student := w.settledIn(created["user"].(map[string]any)["email"].(string), created["temporaryPassword"].(string))

	photo := image.NewRGBA(image.Rect(0, 0, 1600, 1200))
	for i := range photo.Pix {
		photo.Pix[i] = 200
	}
	photo.Set(0, 0, color.RGBA{A: 255})
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, photo, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}

	upload := func(name string, data []byte) sent {
		return teacher.send(http.MethodPost, "/teacher/messages/attachments", new(filePayload(t, name, data)))
	}
	picture := upload("Task 1 - bảo tàng.jpg", encoded.Bytes())
	wantSize := map[string]any{"width": float64(640), "height": float64(480)}
	if picture.status != http.StatusCreated || !sameJSON(picture.json["preview"], wantSize) {
		t.Fatalf("a 1600 × 1200 JPEG: %s, want a 640 × 480 preview", answer(picture))
	}
	word := upload("De cuong.docx", attachmentFixture(t, "word.docx"))
	if preview, held := word.json["preview"]; word.status != http.StatusCreated || !held || preview != nil {
		t.Fatalf("a DOCX: %s, want preview null", answer(word))
	}

	thread := "/teacher/messages/students/" + studentID
	for _, file := range []any{picture.json["id"], word.json["id"]} {
		teacher.must(http.StatusCreated, http.MethodPost, thread, map[string]any{"clientId": uuid.NewString(), "attachmentId": file})
	}
	read := student.must(http.StatusOK, http.MethodGet, "/app/messages/teachers/"+teacher.me(t), nil)
	var shown any
	for _, m := range read["messages"].([]any) {
		if a, _ := m.(map[string]any)["attachment"].(map[string]any); a != nil && a["id"] == picture.json["id"] {
			shown = a["preview"]
		}
	}
	if !sameJSON(shown, wantSize) {
		t.Errorf("the student's thread shows the picture's preview as %v, want %v", shown, wantSize)
	}

	studentURL := "/app/messages/attachments/" + picture.json["id"].(string)
	status, header, raw := student.download(studentURL + "?variant=preview")
	var signed map[string]any
	_ = json.Unmarshal(raw, &signed)
	if status != http.StatusOK || header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("the student's preview URL: %d %q %s", status, header.Get("Cache-Control"), raw)
	}
	link, err := url.Parse(signed["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Get(link.String())
	if err != nil {
		t.Fatal("fetching the signed preview failed")
	}
	served, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	kind, params, err := mime.ParseMediaType(response.Header.Get("Content-Disposition"))
	if response.StatusCode != http.StatusOK || err != nil || kind != "attachment" || params["filename"] != "Task 1 - bảo tàng-preview.jpg" ||
		response.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("the object store served %d, %q, %q", response.StatusCode, response.Header.Get("Content-Disposition"), response.Header.Get("Content-Type"))
	}
	if img, err := jpeg.Decode(bytes.NewReader(served)); err != nil || img.Bounds().Dx() != 640 || img.Bounds().Dy() != 480 {
		t.Errorf("the served preview: %v, %v, want a 640 × 480 JPEG", err, img)
	}

	if got, _, _ := student.download(studentURL + "?variant=original"); got != http.StatusOK {
		t.Errorf("the original's URL: %d, want 200", got)
	}
	if got, _, body := student.download(studentURL + "?variant=thumbnail"); got != http.StatusBadRequest {
		t.Errorf("a variant the contract does not hold: %d %s, want 400", got, body)
	}
	if got, _, _ := teacher.download("/teacher/messages/attachments/" + word.json["id"].(string) + "?variant=preview"); got != http.StatusNotFound {
		t.Errorf("the preview of a DOCX: %d, want 404 as for a missing one", got)
	}
}

// sameJSON compares two decoded JSON values.
func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
