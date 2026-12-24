package application_test

import (
	"context"
	"testing"
	"time"

	"quizzivy/internal/modules/media/application"
	"quizzivy/internal/modules/media/application/query"
	"quizzivy/internal/modules/media/domain"
)

// timedStore remembers how long the last URL was signed for.
type timedStore struct {
	recordingStore
	ttl time.Duration
}

func (s *timedStore) SignedURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	s.ttl = ttl
	return s.recordingStore.SignedURL(ctx, key, ttl)
}

type reaching struct{ scriptedRepo }

func (*reaching) ReachableByStudent(context.Context, string, string) (bool, error) { return true, nil }

func (r *reaching) Get(context.Context, string) (domain.Asset, error) { return r.stored, nil }

// A player asks storage for the next piece of a recording while it plays, so
// the URL has to outlast the recording and not only its first minutes.
func TestAURLOutlastsTheRecordingItPlays(t *testing.T) {
	const short = 3 * time.Minute
	for name, c := range map[string]struct {
		asset domain.Asset
		want  time.Duration
	}{
		"the longest listening file": {domain.Asset{ID: "a", Kind: domain.KindAudio, StorageKey: "a", DurationMs: new(domain.MaxDurationMs)}, short + 45*time.Minute},
		"the longest video":          {domain.Asset{ID: "v", Kind: domain.KindVideo, StorageKey: "v", DurationMs: new(domain.MaxVideoDurationMs)}, short + 30*time.Minute},
		"an image":                   {domain.Asset{ID: "i", Kind: domain.KindImage, StorageKey: "i"}, short},
	} {
		store, repo := &timedStore{}, &reaching{scriptedRepo{stored: c.asset}}
		app := application.New(repo, store, &scriptedAudio{}).WithSignedURLTTL(short)

		if _, err := app.Queries.SignedURL.Handle(context.Background(), query.SignedURL{Asset: c.asset}); err != nil || store.ttl != c.want {
			t.Errorf("%s is signed for %v (%v), want %v", name, store.ttl, err, c.want)
		}
		store.ttl = 0
		from := time.Now()
		minted, err := app.Queries.MintForStudent.Handle(context.Background(), query.MintForStudent{StudentID: "s", AssetID: c.asset.ID})
		if err != nil || store.ttl != c.want {
			t.Errorf("%s is minted for %v (%v), want %v", name, store.ttl, err, c.want)
		}
		if ends := minted.ExpiresAt.Sub(from); ends < c.want || ends > c.want+time.Minute {
			t.Errorf("%s is said to expire %v from now, want %v", name, ends, c.want)
		}
	}
}

// A paper's files are signed until its deadline: the second play of a recording
// starts long after the paper was read.
func TestAURLForAPaperLastsUntilItsDeadline(t *testing.T) {
	const short = 3 * time.Minute
	recording := domain.Asset{ID: "a", Kind: domain.KindAudio, StorageKey: "a", DurationMs: new(20 * 60 * 1000)}
	for name, c := range map[string]struct {
		left, want time.Duration
	}{
		"a deadline in two hours":                        {2 * time.Hour, 2 * time.Hour},
		"a deadline sooner than the recording's end":     {5 * time.Minute, short + 20*time.Minute},
		"a deadline that has passed":                     {-time.Hour, short + 20*time.Minute},
		"an assignment that closes three weeks from now": {21 * 24 * time.Hour, 12 * time.Hour},
	} {
		store, repo := &timedStore{}, &reaching{scriptedRepo{stored: recording}}
		app := application.New(repo, store, &scriptedAudio{}).WithSignedURLTTL(short)
		_, err := app.Queries.MintForStudent.Handle(context.Background(), query.MintForStudent{StudentID: "s", AssetID: "a", Until: time.Now().Add(c.left)})
		if off := (store.ttl - c.want).Abs(); err != nil || off > time.Minute {
			t.Errorf("%s: signed for %v (%v), want %v", name, store.ttl, err, c.want)
		}
	}
}
