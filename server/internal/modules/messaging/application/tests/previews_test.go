//go:build integration

package application_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"quizzivy/internal/core/adapters"
	"quizzivy/internal/modules/messaging/application/command"
	"quizzivy/internal/modules/messaging/application/query"
	"quizzivy/internal/modules/messaging/domain"
	"quizzivy/internal/platform/imagesafe"
)

// DG-234 (Quizzivy/web#222): a picture sent in a message gets a preview the
// thread shows in its bubble, made on upload and, for pictures sent before
// previews existed, by the housekeeping's backfill.

// withPreviews wires the store and the composition root's own preview
// adapter over imagesafe.
func (w *world) withPreviews() *files {
	w.t.Helper()
	store := w.withFiles()
	w.app.WithPreviews(adapters.MessagingPreviews{Processor: imagesafe.New(imagesafe.NewGate(2))})
	return store
}

func picture(t *testing.T, kind string, width, height int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var out bytes.Buffer
	var err error
	if kind == "png" {
		err = png.Encode(&out, img)
	} else {
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 90})
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// previewOf decodes the stored preview and checks it is a JPEG of size.
func previewOf(t *testing.T, store *files, id string, size *domain.ImagePreview) {
	t.Helper()
	object, ok := store.objects[domain.PreviewKey(id)]
	if !ok {
		t.Fatalf("no preview stored at %s", domain.PreviewKey(id))
	}
	if object.mime != domain.MimePreview {
		t.Errorf("the preview is stored as %s, want image/jpeg", object.mime)
	}
	img, err := jpeg.Decode(bytes.NewReader(object.data))
	if err != nil {
		t.Fatalf("the preview is not a jpeg: %v", err)
	}
	if size == nil || img.Bounds().Dx() != size.Width || img.Bounds().Dy() != size.Height {
		t.Errorf("the preview is %v, the file says %+v", img.Bounds(), size)
	}
}

func TestAnUploadedPictureGetsAPreviewAndOtherFilesNone(t *testing.T) {
	w := newWorld(t)
	store := w.withPreviews()
	teacher := w.user("Cô Hạnh", "teacher")

	for _, c := range []struct {
		name string
		data []byte
		want domain.ImagePreview
	}{
		{"Task 1.png", picture(t, "png", 1600, 1200, color.NRGBA{R: 200, A: 255}), domain.ImagePreview{Width: 640, Height: 480}},
		{"bang.jpg", picture(t, "jpeg", 900, 1800, color.NRGBA{G: 200, A: 255}), domain.ImagePreview{Width: 320, Height: 640}},
		{"nho.jpg", picture(t, "jpeg", 200, 120, color.NRGBA{B: 200, A: 255}), domain.ImagePreview{Width: 200, Height: 120}},
	} {
		got := w.mustUpload(teacher, c.name, c.data)
		if got.Preview == nil || *got.Preview != c.want {
			t.Errorf("%s: preview %+v, want %+v", c.name, got.Preview, c.want)
			continue
		}
		previewOf(t, store, got.ID, got.Preview)
		var key string
		var tried bool
		w.value(`SELECT preview_key FROM app.message_attachments WHERE id = $1::uuid`, &key, got.ID)
		w.value(`SELECT preview_tried FROM app.message_attachments WHERE id = $1::uuid`, &tried, got.ID)
		if key != domain.PreviewKey(got.ID) || !tried {
			t.Errorf("%s: the row holds %q, tried %v", c.name, key, tried)
		}
	}

	pdf := w.mustUpload(teacher, "De.pdf", fixture(t, "document.pdf"))
	if pdf.Preview != nil || store.has(domain.PreviewKey(pdf.ID)) {
		t.Errorf("a PDF: preview %+v, object %v, want none", pdf.Preview, store.has(domain.PreviewKey(pdf.ID)))
	}
	var tried bool
	w.value(`SELECT preview_tried FROM app.message_attachments WHERE id = $1::uuid`, &tried, pdf.ID)
	if tried {
		t.Error("a PDF is marked tried, want a file that is not a picture never tried")
	}
}

func TestAPictureTooCostlyToDecodeIsKeptWithNoPreview(t *testing.T) {
	w := newWorld(t)
	store := w.withPreviews()
	teacher := w.user("Cô Hạnh", "teacher")
	// 3700 × 3700 with transparency needs about 55 MB to decode, over the
	// budget every image the server decodes keeps to.
	big := picture(t, "png", 3700, 3700, color.NRGBA{R: 10, G: 20, B: 30, A: 128})

	got, err := w.upload(teacher, "to.png", big)
	if err != nil {
		t.Fatalf("the upload: %v, want it accepted", err)
	}
	if got.Preview != nil || store.has(domain.PreviewKey(got.ID)) || !store.has(domain.StorageKey(got.ID, domain.MimePNG)) {
		t.Errorf("preview %+v, preview object %v, file object %v: want the file kept with no preview",
			got.Preview, store.has(domain.PreviewKey(got.ID)), store.has(domain.StorageKey(got.ID, domain.MimePNG)))
	}
	var tried bool
	w.value(`SELECT preview_tried FROM app.message_attachments WHERE id = $1::uuid`, &tried, got.ID)
	if !tried {
		t.Error("the picture is not marked tried, so the backfill would try it again every day")
	}
}

func TestThePreviewVariantSignsThePreviewForTheSameReadersOnly(t *testing.T) {
	w := newWorld(t)
	store := w.withPreviews()
	teacher, colleague := w.user("Cô Hạnh", "teacher"), w.user("Thầy Tùng", "teacher")
	class := w.class(teacher, "Lớp 8A")
	student, outsider := w.user("Học viên Mai", "student"), w.user("Học viên Bình", "student")
	w.enrol(class, student)
	ctx := context.Background()

	photo := w.mustUpload(teacher, "Task 1 - bảo tàng.jpg", picture(t, "jpeg", 1200, 800, color.NRGBA{R: 90, A: 255}))
	pdf := w.mustUpload(teacher, "De.pdf", fixture(t, "document.pdf"))
	for _, id := range []string{photo.ID, pdf.ID} {
		if _, err := w.postFile(by(teacher), student, id, nil); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := w.app.Queries.StudentAttachmentURL.Handle(ctx, query.StudentAttachmentURL{StudentID: student, ID: photo.ID, Variant: domain.VariantPreview}); err != nil {
		t.Fatalf("the student's preview: %v", err)
	}
	last := store.signed[len(store.signed)-1]
	if last.key != domain.PreviewKey(photo.ID) || last.filename != "Task 1 - bảo tàng-preview.jpg" || last.mime != domain.MimePreview || last.ttl != 5*time.Minute {
		t.Errorf("the preview's signature named %+v", last)
	}
	if _, err := w.app.Queries.StaffAttachmentURL.Handle(ctx, query.StaffAttachmentURL{ReaderID: teacher, Scope: by(teacher).Scope, ID: photo.ID, Variant: domain.VariantOriginal}); err != nil {
		t.Fatal(err)
	}
	if last := store.signed[len(store.signed)-1]; last.key != domain.StorageKey(photo.ID, domain.MimeJPEG) || last.mime != domain.MimeJPEG {
		t.Errorf("the original's signature named %+v", last)
	}

	_, err := w.app.Queries.StudentAttachmentURL.Handle(ctx, query.StudentAttachmentURL{StudentID: student, ID: pdf.ID, Variant: domain.VariantPreview})
	wantErr(t, "the preview of a PDF", err, domain.ErrAttachmentNotFound)
	_, err = w.app.Queries.StudentAttachmentURL.Handle(ctx, query.StudentAttachmentURL{StudentID: outsider, ID: photo.ID, Variant: domain.VariantPreview})
	wantErr(t, "another student's preview", err, domain.ErrAttachmentNotFound)
	_, err = w.app.Queries.StaffAttachmentURL.Handle(ctx, query.StaffAttachmentURL{ReaderID: colleague, Scope: by(colleague).Scope, ID: photo.ID, Variant: domain.VariantPreview})
	wantErr(t, "a preview in another teacher's thread", err, domain.ErrAttachmentNotFound)
}

func TestTheSweepsTreatAPreviewAsPartOfItsFile(t *testing.T) {
	w := newWorld(t)
	store := w.withPreviews()
	teacher := w.user("Cô Hạnh", "teacher")
	student := w.user("Học viên Mai", "student")
	w.enrol(w.class(teacher, "Lớp 8A"), student)
	ctx := context.Background()

	// Two pictures uploaded a day ago: one left unsent, one sent.
	unsent, sent := w.backdatedPicture(store, teacher, 25*time.Hour), w.backdatedPicture(store, teacher, 25*time.Hour)
	if _, err := w.postFile(by(teacher), student, sent, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.app.Commands.SweepUnsentAttachments.Handle(ctx, command.SweepUnsentAttachments{Limit: 500}); err != nil {
		t.Fatal(err)
	}
	if store.has(domain.PreviewKey(unsent)) || store.has(domain.StorageKey(unsent, domain.MimeJPEG)) {
		t.Error("an unsent picture's file or preview outlived its row")
	}
	if _, err := w.app.Commands.SweepAttachmentObjects.Handle(ctx, command.SweepAttachmentObjects{Limit: 500}); err != nil {
		t.Fatal(err)
	}
	if !store.has(domain.PreviewKey(sent)) || !store.has(domain.StorageKey(sent, domain.MimeJPEG)) {
		t.Error("the object sweep removed a sent picture's file or preview, which its row names")
	}
	orphan := domain.PreviewKey(uuid.NewString())
	store.put(orphan, time.Now().Add(-25*time.Hour))
	if _, err := w.app.Commands.SweepAttachmentObjects.Handle(ctx, command.SweepAttachmentObjects{Limit: 500}); err != nil {
		t.Fatal(err)
	}
	if store.has(orphan) {
		t.Error("a preview no row names was kept")
	}
}

// backdatedPicture records a picture uploaded ago with its preview, its row
// and both objects, as the upload would have then. The app role may not
// change a file's row (00163), so the row is written with its time.
func (w *world) backdatedPicture(store *files, uploader string, ago time.Duration) string {
	w.t.Helper()
	id := uuid.NewString()
	w.exec(`INSERT INTO app.message_attachments (id, uploaded_by, storage_key, mime_type, bytes, original_filename, checksum_sha256,
	                                              preview_key, preview_width, preview_height, preview_tried, created_at)
		VALUES ($1::uuid, $2::uuid, $3, 'image/jpeg', 10, 'anh.jpg', sha256('x'::bytea), $4, 640, 457, true, now() - make_interval(secs => $5))`,
		id, uploader, domain.StorageKey(id, domain.MimeJPEG), domain.PreviewKey(id), ago.Seconds())
	store.put(domain.StorageKey(id, domain.MimeJPEG), time.Now().Add(-ago))
	store.put(domain.PreviewKey(id), time.Now().Add(-ago))
	return id
}

// untried records a picture as the v0.16.4 upload did: its row with no
// preview, never tried, and its object.
func (w *world) untried(store *files, uploader string, data []byte) string {
	w.t.Helper()
	id := uuid.NewString()
	key := domain.StorageKey(id, domain.MimeJPEG)
	w.exec(`INSERT INTO app.message_attachments (id, uploaded_by, storage_key, mime_type, bytes, original_filename, checksum_sha256)
		VALUES ($1::uuid, $2::uuid, $3, 'image/jpeg', $4, 'cu.jpg', sha256('x'::bytea))`, id, uploader, key, len(data))
	store.mu.Lock()
	store.objects[key] = stored{data: data, mime: domain.MimeJPEG, writtenAt: time.Now()}
	store.mu.Unlock()
	return id
}

func TestTheBackfillMakesThePreviewsOfOlderPicturesOnce(t *testing.T) {
	w := newWorld(t)
	store := w.withPreviews()
	teacher := w.user("Cô Hạnh", "teacher")
	ctx := context.Background()

	photo := w.untried(store, teacher, picture(t, "jpeg", 1280, 960, color.NRGBA{G: 120, A: 255}))
	gone := w.untried(store, teacher, picture(t, "jpeg", 300, 300, color.NRGBA{B: 120, A: 255}))
	store.mu.Lock()
	delete(store.objects, domain.StorageKey(gone, domain.MimeJPEG))
	store.mu.Unlock()
	broken := w.untried(store, teacher, []byte("\xff\xd8\xff not really a jpeg"))
	pdf := w.mustUpload(teacher, "De.pdf", fixture(t, "document.pdf"))

	made, err := w.app.Commands.MakePreviews.Handle(ctx, command.MakePreviews{Limit: 10})
	if err != nil || made != 3 {
		t.Fatalf("the backfill: %d, %v, want the three pictures settled", made, err)
	}
	var width, height int
	w.value(`SELECT preview_width FROM app.message_attachments WHERE id = $1::uuid`, &width, photo)
	w.value(`SELECT preview_height FROM app.message_attachments WHERE id = $1::uuid`, &height, photo)
	previewOf(t, store, photo, &domain.ImagePreview{Width: width, Height: height})
	if width != 640 || height != 480 {
		t.Errorf("the older photo's preview is %d × %d, want 640 × 480", width, height)
	}
	for name, id := range map[string]string{"a picture whose object is gone": gone, "a picture that does not decode": broken} {
		var tried bool
		var key *string
		w.value(`SELECT preview_tried FROM app.message_attachments WHERE id = $1::uuid`, &tried, id)
		w.value(`SELECT preview_key FROM app.message_attachments WHERE id = $1::uuid`, &key, id)
		if !tried || key != nil {
			t.Errorf("%s: tried %v, key %v, want tried with no preview", name, tried, key)
		}
	}
	if store.has(domain.PreviewKey(pdf.ID)) {
		t.Error("the backfill made a preview of a PDF")
	}

	again, err := w.app.Commands.MakePreviews.Handle(ctx, command.MakePreviews{Limit: 10})
	if err != nil || again != 0 {
		t.Errorf("a second run: %d, %v, want nothing left to do", again, err)
	}
}

func TestTheBackfillStopsOnAStoreFailureAndLeavesThePictureForTheNextRun(t *testing.T) {
	w := newWorld(t)
	store := w.withPreviews()
	teacher := w.user("Cô Hạnh", "teacher")
	photo := w.untried(store, teacher, picture(t, "jpeg", 800, 600, color.NRGBA{R: 120, A: 255}))
	store.failOpen = true

	made, err := w.app.Commands.MakePreviews.Handle(context.Background(), command.MakePreviews{Limit: 10})
	if err == nil || made != 0 {
		t.Fatalf("with the store down: %d, %v, want an error and nothing settled", made, err)
	}
	var tried bool
	w.value(`SELECT preview_tried FROM app.message_attachments WHERE id = $1::uuid`, &tried, photo)
	if tried {
		t.Error("a picture the store could not read was marked tried")
	}
}

// racingPreviews removes the picture's row while its preview is made, as the
// unsent sweep may.
type racingPreviews struct {
	inner  adapters.MessagingPreviews
	remove func()
}

func (r racingPreviews) Preview(ctx context.Context, picture io.Reader) ([]byte, domain.ImagePreview, error) {
	r.remove()
	return r.inner.Preview(ctx, picture)
}

func TestABackfilledPreviewOfAFileRemovedMeanwhileIsRemovedToo(t *testing.T) {
	w := newWorld(t)
	store := w.withFiles()
	teacher := w.user("Cô Hạnh", "teacher")
	photo := w.untried(store, teacher, picture(t, "jpeg", 800, 600, color.NRGBA{R: 120, A: 255}))
	w.app.WithPreviews(racingPreviews{
		inner:  adapters.MessagingPreviews{Processor: imagesafe.New(imagesafe.NewGate(1))},
		remove: func() { w.exec(`DELETE FROM app.message_attachments WHERE id = $1::uuid`, photo) },
	})

	if _, err := w.app.Commands.MakePreviews.Handle(context.Background(), command.MakePreviews{Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if store.has(domain.PreviewKey(photo)) {
		t.Error("the preview of a file removed meanwhile was left in the store")
	}
}

func TestAnUploadWithoutPreviewsLeavesThePictureToTheBackfill(t *testing.T) {
	w := newWorld(t)
	store := w.withFiles()
	teacher := w.user("Cô Hạnh", "teacher")
	got := w.mustUpload(teacher, "anh.jpg", picture(t, "jpeg", 800, 600, color.NRGBA{R: 1, A: 255}))
	var tried bool
	w.value(`SELECT preview_tried FROM app.message_attachments WHERE id = $1::uuid`, &tried, got.ID)
	if got.Preview != nil || tried || store.has(domain.PreviewKey(got.ID)) {
		t.Errorf("preview %+v, tried %v: want the picture left untried", got.Preview, tried)
	}
}
