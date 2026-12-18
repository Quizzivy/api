package adapters

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	courseshttp "quizzivy/internal/modules/courses/http"
	mediaapp "quizzivy/internal/modules/media/application"
	mediaquery "quizzivy/internal/modules/media/application/query"
	mediadomain "quizzivy/internal/modules/media/domain"
	mediarepo "quizzivy/internal/modules/media/repositories"
	"quizzivy/internal/shared/access"
)

// LessonFiles answers the courses module's Files port from the media
// application, and its repository's Files from the media repository: the row
// lock that a delete and a replacement of the file wait for. A nil application
// knows no file.
type LessonFiles struct{ Media *mediaapp.Application }

func (f LessonFiles) Kinds(ctx context.Context, scope access.Scope, ids []string) (map[string]string, error) {
	if f.Media == nil {
		return nil, nil
	}
	readable, err := f.Media.Queries.Readable.Handle(ctx, mediaquery.Readable{Scope: scope, IDs: ids})
	if err != nil {
		return nil, err
	}
	kinds := make(map[string]string, len(readable))
	for id, kind := range readable {
		kinds[id] = string(kind)
	}
	return kinds, nil
}

func (LessonFiles) Lock(ctx context.Context, tx pgx.Tx, assetID string) (bool, error) {
	err := mediarepo.LockForVersionUse(ctx, tx, assetID)
	if errors.Is(err, mediadomain.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// CoursesMedia is the media port for the courses transport, nil when object storage is off.
func CoursesMedia(app *mediaapp.Application) courseshttp.Media {
	if app == nil {
		return nil
	}
	return Media{app: app}
}
