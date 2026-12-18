// Package support is what the courses module's handlers share.
package support

import (
	"context"
	"fmt"
	"time"

	"quizzivy/internal/modules/courses/application/ports"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/opt"
)

// Service carries the store, the media library and the clock.
type Service struct {
	Repo  domain.Repository
	Files ports.Files
	Now   func() time.Time
}

// Write is by's change, now.
func (s *Service) Write(by actor.Actor) domain.Write { return domain.Write{Actor: by, Now: s.Now()} }

// CheckFiles refuses a change that names a file by may not read.
func (s *Service) CheckFiles(ctx context.Context, by actor.Actor, change domain.LessonChange) error {
	var ids []string
	media := opt.Deref(change.MediaID)
	if media != "" {
		ids = append(ids, media)
	}
	for _, asset := range change.Assets {
		ids = append(ids, asset.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	kinds, err := s.Files.Kinds(ctx, by.Scope, ids)
	if err != nil {
		return fmt.Errorf("courses: files: %w", err)
	}
	if _, readable := kinds[media]; media != "" && !readable {
		return domain.FileNotFound("mediaAssetId")
	}
	for _, asset := range change.Assets {
		if kinds[asset.ID] != asset.Kind {
			return domain.FileNotFound("body")
		}
	}
	return nil
}
