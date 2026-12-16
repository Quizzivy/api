// Package application is the gradebook's use cases: reads only, the
// gradebook (T-R9.2), its export (T-R9.3), Reports (T-R9.4) and a
// student's grades (T-R9.5).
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
	Export    cqrs.QueryHandler[query.Export, query.Exported]
	// StudentGrades is the student's own Grades page (T-R9.5).
	StudentGrades cqrs.QueryHandler[query.StudentGrades, domain.StudentGrades]
	// Reports is a teacher's Reports page (T-R9.4).
	Reports cqrs.QueryHandler[query.Reports, domain.Report]
}

// New builds the application over repo. Until WithZones every account is
// read in domain.DefaultZone.
func New(repo domain.Repository) *Application {
	service := &support.Service{Repo: repo, Now: time.Now}
	return &Application{
		Queries: Queries{
			Gradebook:     query.GradebookHandler{Service: service},
			Export:        query.ExportHandler{Service: service},
			StudentGrades: query.StudentGradesHandler{Service: service},
			Reports:       query.ReportsHandler{Service: service},
		},
		service: service,
	}
}

// WithZones reads each caller's dates in their profile's zone.
func (a *Application) WithZones(z ports.Zones) *Application {
	a.service.Zones = z
	return a
}

// WithExportCaps replaces the export's caps, for tests.
func (a *Application) WithExportCaps(caps domain.ExportCaps) *Application {
	a.service.ExportCaps = caps
	return a
}

// WithClock replaces the clock, for tests.
func (a *Application) WithClock(now func() time.Time) *Application {
	a.service.Now = now
	return a
}
