// Package ports names what the courses module needs from the others.
package ports

import (
	"context"

	"quizzivy/internal/shared/access"
)

// Files answers which files of the media library a caller may read.
type Files interface {
	// Kinds is the type of each of ids that scope may read, by id. A file that is
	// missing, deleted or not readable is left out.
	Kinds(ctx context.Context, scope access.Scope, ids []string) (map[string]string, error)
}
