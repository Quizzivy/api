// Package application is the gradebook's use cases: reads only (T-R9.2).
package application

import (
	"time"

	"quizzivy/internal/modules/gradebook/application/internal/support"
	"quizzivy/internal/modules/gradebook/application/ports"
	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/shared/cqrs"
)

// Application is every use case of the module; it has no commands.
type Application struct {
	Queries Queries
	service *support.Service
}

// Queries are the module's reads.
type Queries struct {
	Gradebook cqrs.QueryHandler[query.Gradebook, domain.Gradebook]
}

// New builds the application over repo. Until WithZones every account is
// read in domain.DefaultZone.
func New(repo domain.Repository) *Application {
	service := &support.Service{Repo: repo, Now: time.Now}
	return &Application{
		Queries: Queries{Gradebook: query.GradebookHandler{Service: service}},
		service: service,
	}
}

// WithZones reads each caller's dates in their profile's zone.
func (a *Application) WithZones(z ports.Zones) *Application {
	a.service.Zones = z
	return a
}

// WithClock replaces the clock, for tests.
func (a *Application) WithClock(now func() time.Time) *Application {
	a.service.Now = now
	return a
}
