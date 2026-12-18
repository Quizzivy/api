// Package support is what the vocabulary module's handlers share.
package support

import (
	"context"
	"fmt"
	"time"

	"quizzivy/internal/modules/vocabulary/application/ports"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/actor"
)

// Service carries the store, the recordings (nil: no word can have one) and the
// clock.
type Service struct {
	Repo       domain.Repository
	Recordings ports.Recordings
	Now        func() time.Time
}

// Write is by's change, now.
func (s *Service) Write(by actor.Actor) domain.Write { return domain.Write{Actor: by, Now: s.Now()} }

// CheckRecording is domain.ErrRecordingNotFound when fields give a word a file
// that by may not use as its recording.
func (s *Service) CheckRecording(ctx context.Context, by actor.Actor, fields domain.WordFields) error {
	if fields.AudioAssetID == nil || *fields.AudioAssetID == "" {
		return nil
	}
	if s.Recordings == nil {
		return domain.ErrRecordingNotFound
	}
	readable, err := s.Recordings.Readable(ctx, by.Scope, *fields.AudioAssetID)
	if err != nil {
		return fmt.Errorf("vocabulary: recording: %w", err)
	}
	if !readable {
		return domain.ErrRecordingNotFound
	}
	return nil
}
