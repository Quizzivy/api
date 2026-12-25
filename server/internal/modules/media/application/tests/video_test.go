package application_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"quizzivy/internal/modules/media/application/command"
	"quizzivy/internal/modules/media/domain"
)

var mp4Head = []byte("\x00\x00\x00\x18ftypisom")

type scriptedVideo struct {
	durationMs int
	sound      bool
	err        error
}

func (scriptedVideo) MayBeVideo(head []byte) bool { return bytes.Equal(head, mp4Head) }

func (p scriptedVideo) Video(r io.ReaderAt, _ int64) (string, int, bool, error) {
	head := make([]byte, len(mp4Head))
	if _, err := r.ReadAt(head, 0); err != nil || !bytes.Equal(head, mp4Head) {
		return "", 0, false, nil
	}
	return "video/mp4", p.durationMs, !p.sound, p.err
}

func videoBench(p scriptedVideo) *bench {
	b := newBench()
	b.app.WithVideoProbe(p)
	return b
}

func mp4Of(t *testing.T, size int64) *streamed {
	return &streamed{t: t, body: io.MultiReader(bytes.NewReader(mp4Head), io.LimitReader(zeros{}, size-int64(len(mp4Head))))}
}

func (b *bench) send(body io.Reader, arrival command.Arrival) (domain.Asset, error) {
	return b.app.Commands.Upload.Handle(context.Background(), command.Upload{Filename: "Bài 1.mp4", Body: body, UploaderID: uploader, Arrival: arrival})
}

func TestAVideoOfExactlyTheLimitIsStored(t *testing.T) {
	b := videoBench(scriptedVideo{durationMs: domain.MaxVideoDurationMs})
	moreTime := 0
	if _, err := b.send(mp4Of(t, domain.MaxVideoBytes), command.Arrival{MoreTime: func() { moreTime++ }}); err != nil {
		t.Fatalf("a video of exactly %d bytes: %v", domain.MaxVideoBytes, err)
	}
	if len(b.store.puts) != 1 || len(b.repo.inserts) != 1 {
		t.Fatalf("puts %v and %d inserts, want one of each", b.store.puts, len(b.repo.inserts))
	}
	put, in := b.store.puts[0], b.repo.inserts[0]
	if put.key != "video/"+in.ID+".mp4" || put.contentType != "video/mp4" || put.read != domain.MaxVideoBytes {
		t.Errorf("the object was put as %+v, want the whole file as video/mp4", put)
	}
	if in.Kind != domain.KindVideo || in.DurationMs == nil || *in.DurationMs != domain.MaxVideoDurationMs || in.Width != nil {
		t.Errorf("the row is %s lasting %v, want a video and its duration", in.Kind, in.DurationMs)
	}
	if moreTime != 1 || b.audio.calls != 0 {
		t.Errorf("the deadline moved %d times and audio was probed %d times, want once and never", moreTime, b.audio.calls)
	}
}

func TestAVideoPastItsLimitsStoresNothing(t *testing.T) {
	long := scriptedVideo{durationMs: domain.MaxVideoDurationMs + 1}
	for name, c := range map[string]struct {
		probe scriptedVideo
		size  int64
		want  error
	}{
		"a byte over":             {scriptedVideo{durationMs: 1000}, domain.MaxVideoBytes + 1, domain.ErrTooLarge},
		"a millisecond over":      {long, 4096, domain.ErrVideoTooLong},
		"unreadable":              {scriptedVideo{err: domain.ErrUnmeasurable}, 4096, domain.ErrUnmeasurable},
		"sound over audio's size": {scriptedVideo{sound: true}, domain.MaxAudioBytes + 1, domain.ErrTooLarge},
	} {
		b := videoBench(c.probe)
		_, err := b.send(mp4Of(t, c.size), command.Arrival{})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		b.nothingStored(t)
	}
}

func TestAnMP4OfSoundAloneIsStoredAsAudio(t *testing.T) {
	b := videoBench(scriptedVideo{sound: true})
	if _, err := b.send(mp4Of(t, domain.MaxAudioBytes), command.Arrival{}); err != nil {
		t.Fatal(err)
	}
	if b.audio.calls != 1 || b.repo.inserts[0].Kind != domain.KindAudio {
		t.Errorf("probed as audio %d times and stored as %s, want audio", b.audio.calls, b.repo.inserts[0].Kind)
	}
}

func TestOnlyAFileThatMayBeLongIsGivenMoreTime(t *testing.T) {
	b := videoBench(scriptedVideo{durationMs: 1000})
	moreTime := 0
	if _, err := b.send(audioOf(t, 4096), command.Arrival{MoreTime: func() { moreTime++ }}); err != nil || moreTime != 1 {
		t.Fatalf("audio: %v with the deadline moved %d times, want it stored and once", err, moreTime)
	}
	still := command.Arrival{MoreTime: func() { t.Error("a file that is neither audio nor a video moved the deadline") }}
	if _, err := b.send(imageOf(t, 4096), still); err != nil {
		t.Fatal(err)
	}
	if _, err := b.send(unknownOf(t, 4096), still); err != nil && !errors.Is(err, domain.ErrUnsupportedType) {
		t.Fatal(err)
	}
	if _, err := b.send(audioOf(t, domain.MaxAudioBytes+1), command.Arrival{}); !errors.Is(err, domain.ErrTooLarge) {
		t.Errorf("audio a byte over: %v, want it refused as too large", err)
	}
}

// held is a body that stops, once past read bytes, until it is let go.
type held struct {
	body          io.Reader
	left          int64
	reached, open chan struct{}
}

func (h *held) Read(p []byte) (int, error) {
	if h.left <= 0 {
		select {
		case <-h.reached:
		default:
			close(h.reached)
		}
		<-h.open
	}
	n, err := h.body.Read(p)
	h.left -= int64(n)
	return n, err
}

func TestOneLargeUploadIsTakenAtATime(t *testing.T) {
	b := videoBench(scriptedVideo{durationMs: 1000})
	const large = domain.LargeBytes + 1<<20
	first := &held{body: audioOf(t, large), left: domain.LargeBytes + 1<<19, reached: make(chan struct{}), open: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, err := b.send(first, command.Arrival{})
		done <- err
	}()
	<-first.reached

	declared := mp4Of(t, large)
	if _, err := b.send(declared, command.Arrival{DeclaredBytes: large + 1<<18}); !errors.Is(err, domain.ErrUploadBusy) {
		t.Errorf("a second large upload: %v, want it told the server is busy", err)
	}
	if declared.read > copyBufferBytes {
		t.Errorf("%d bytes of a declared large upload were read before it was refused", declared.read)
	}
	for name, body := range map[string]io.Reader{"a video": mp4Of(t, large), "a recording": audioOf(t, large)} {
		if _, err := b.send(body, command.Arrival{}); !errors.Is(err, domain.ErrUploadBusy) {
			t.Errorf("%s as a second large upload of undeclared length: %v, want it told the server is busy", name, err)
		}
	}
	b.nothingStored(t)
	if _, err := b.send(mp4Of(t, domain.LargeBytes), command.Arrival{DeclaredBytes: domain.LargeBytes + 4096}); err != nil {
		t.Errorf("a video that is not a large upload, beside one: %v, want it stored", err)
	}
	if _, err := b.send(imageOf(t, 4096), command.Arrival{DeclaredBytes: large}); err != nil {
		t.Errorf("an image beside a large upload: %v, want it stored", err)
	}
	close(first.open)
	if err := <-done; err != nil {
		t.Fatalf("the first upload: %v", err)
	}

	// A refused large upload gives its place back as a stored one does.
	if _, err := b.send(mp4Of(t, domain.MaxVideoBytes+1), command.Arrival{}); !errors.Is(err, domain.ErrTooLarge) {
		t.Fatalf("over the limit: %v", err)
	}
	if _, err := b.send(mp4Of(t, large), command.Arrival{DeclaredBytes: large + 4096}); err != nil {
		t.Errorf("a large upload after the others ended: %v, want it stored", err)
	}
}
