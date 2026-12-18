// Package ports is what the vocabulary module needs of other modules.
package ports

import (
	"context"

	"quizzivy/internal/shared/access"
)

// Recordings tells whether a file can be a word's recording: an audio file the
// scope may read. A missing file and an unreadable one answer false alike.
type Recordings interface {
	Readable(ctx context.Context, scope access.Scope, assetID string) (bool, error)
}
