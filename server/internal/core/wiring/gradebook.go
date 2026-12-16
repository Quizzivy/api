package wiring

import (
	"quizzivy/internal/core/adapters"
	gradebookapp "quizzivy/internal/modules/gradebook/application"
	gradebookhttp "quizzivy/internal/modules/gradebook/http"
	gradebookrepo "quizzivy/internal/modules/gradebook/repositories"
	identityapp "quizzivy/internal/modules/identity/application"
	"quizzivy/internal/platform/db"
)

// gradebook is R9's read models over the results (T-R9.2), reading each
// caller's dates, a term's days and an assignment's close, in their profile's
// zone through identity. It reads the other modules' tables and writes none.
func gradebook(dbx db.Context, identity *identityapp.Application) gradebookhttp.Gradebook {
	app := gradebookapp.New(gradebookrepo.NewPostgres(dbx)).
		WithZones(adapters.ProfileZone{Query: identity.Queries.EffectiveZone})
	return gradebookhttp.NewGradebook(app)
}
