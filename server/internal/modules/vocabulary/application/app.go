// Package application is the vocabulary module's use cases (T-R10.4): a
// teacher's word lists and their words, adding words from a file or a pasted
// text, and how the teacher's classes are doing with a list.
package application

import (
	"time"

	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/application/internal/support"
	"quizzivy/internal/modules/vocabulary/application/ports"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/cqrs"
)

// Application is every use case of the module: commands change it, queries read it.
type Application struct {
	Commands Commands
	Queries  Queries
	service  *support.Service
}

// Commands are the module's writes.
type Commands struct {
	CreateList  cqrs.CommandHandler[command.CreateList, domain.List]
	UpdateList  cqrs.CommandHandler[command.UpdateList, domain.List]
	DeleteList  cqrs.CommandHandler[command.DeleteList, cqrs.Nothing]
	ImportWords cqrs.CommandHandler[command.ImportWords, domain.Imported]
	AddWord     cqrs.CommandHandler[command.AddWord, domain.Word]
	UpdateWord  cqrs.CommandHandler[command.UpdateWord, domain.Word]
	DeleteWord  cqrs.CommandHandler[command.DeleteWord, cqrs.Nothing]
	BulkWords   cqrs.CommandHandler[command.BulkWords, domain.BulkResult]
}

// Queries are the module's reads.
type Queries struct {
	Lists    cqrs.QueryHandler[query.Lists, query.ListPage]
	GetList  cqrs.QueryHandler[query.GetList, domain.List]
	Words    cqrs.QueryHandler[query.Words, query.WordPage]
	Stats    cqrs.QueryHandler[query.Stats, domain.ListStats]
	Classes  cqrs.QueryHandler[query.Classes, []domain.ClassProgress]
	Students cqrs.QueryHandler[query.Students, query.StudentPage]
}

// New builds the application over repo. Until WithRecordings no word can be
// given a recording.
func New(repo domain.Repository) *Application {
	service := &support.Service{Repo: repo, Now: time.Now}
	return &Application{
		Commands: Commands{
			CreateList:  command.CreateListHandler{Service: service},
			UpdateList:  command.UpdateListHandler{Service: service},
			DeleteList:  command.DeleteListHandler{Service: service},
			ImportWords: command.ImportWordsHandler{Service: service},
			AddWord:     command.AddWordHandler{Service: service},
			UpdateWord:  command.UpdateWordHandler{Service: service},
			DeleteWord:  command.DeleteWordHandler{Service: service},
			BulkWords:   command.BulkWordsHandler{Service: service},
		},
		Queries: Queries{
			Lists:    query.ListsHandler{Service: service},
			GetList:  query.GetListHandler{Service: service},
			Words:    query.WordsHandler{Service: service},
			Stats:    query.StatsHandler{Service: service},
			Classes:  query.ClassesHandler{Service: service},
			Students: query.StudentsHandler{Service: service},
		},
		service: service,
	}
}

// WithRecordings lets a word be given a recording that recordings can read.
func (a *Application) WithRecordings(recordings ports.Recordings) *Application {
	a.service.Recordings = recordings
	return a
}

// SetClock replaces the time source. Tests only.
func (a *Application) SetClock(now func() time.Time) { a.service.Now = now }
