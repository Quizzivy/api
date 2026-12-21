package wiring

import (
	"log/slog"

	"quizzivy/internal/core/adapters"
	coursesapp "quizzivy/internal/modules/courses/application"
	identityapp "quizzivy/internal/modules/identity/application"
	questionsapp "quizzivy/internal/modules/questions/application"
	sharingapp "quizzivy/internal/modules/sharing/application"
	sharingports "quizzivy/internal/modules/sharing/application/ports"
	sharinghttp "quizzivy/internal/modules/sharing/http"
	sharingrepo "quizzivy/internal/modules/sharing/repositories"
	testsapp "quizzivy/internal/modules/tests/application"
	vocabularyapp "quizzivy/internal/modules/vocabulary/application"
	"quizzivy/internal/platform/db"
)

type sharingModules struct {
	tests      *testsapp.Application
	questions  *questionsapp.Application
	vocabulary *vocabularyapp.Application
	courses    *coursesapp.Application
	identity   *identityapp.Application
	notifier   sharingports.Notifier
}

// sharing keeps the grants of tests, question sets, word lists and courses,
// resolving each through its own module's read rule, signs the photos the share dialog shows through
// identity, and tells new recipients through notifications.
func sharing(dbx db.Context, m sharingModules, logger *slog.Logger) (*sharingapp.Application, sharinghttp.Sharing) {
	app := sharingapp.New(sharingrepo.NewPostgres(dbx), adapters.SharedContent{
		Tests: m.tests.Queries.Ownership, Sets: m.questions.Queries.GetSet, WordLists: m.vocabulary.Queries.GetList, Courses: m.courses.Queries.Course,
	}).
		WithAvatars(adapters.TeacherPhotos{Query: m.identity.Queries.AvatarURL}).
		WithNotifier(m.notifier, logger)
	return app, sharinghttp.NewSharing(app)
}
