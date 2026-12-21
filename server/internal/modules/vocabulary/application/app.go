// Package application is the vocabulary module's use cases (T-R10.4, T-R10.5): a
// teacher's word lists and their words, adding words from a file or a pasted
// text, the classes that practise a list and how they are doing, and a
// student's flashcards.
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
	CopyList    cqrs.CommandHandler[command.CopyList, domain.List]
	ImportWords cqrs.CommandHandler[command.ImportWords, domain.Imported]
	AddWord     cqrs.CommandHandler[command.AddWord, domain.Word]
	UpdateWord  cqrs.CommandHandler[command.UpdateWord, domain.Word]
	DeleteWord  cqrs.CommandHandler[command.DeleteWord, cqrs.Nothing]
	BulkWords   cqrs.CommandHandler[command.BulkWords, domain.BulkResult]
	AddClasses  cqrs.CommandHandler[command.AddClasses, []domain.ClassProgress]
	UpdateClass cqrs.CommandHandler[command.UpdateClass, domain.ClassProgress]
	RemoveClass cqrs.CommandHandler[command.RemoveClass, cqrs.Nothing]
	Review      cqrs.CommandHandler[command.Review, domain.Scheduled]
}

// Queries are the module's reads.
type Queries struct {
	Lists      cqrs.QueryHandler[query.Lists, query.ListPage]
	GetList    cqrs.QueryHandler[query.GetList, domain.List]
	Words      cqrs.QueryHandler[query.Words, query.WordPage]
	Stats      cqrs.QueryHandler[query.Stats, domain.ListStats]
	Classes    cqrs.QueryHandler[query.Classes, []domain.ClassProgress]
	Students   cqrs.QueryHandler[query.Students, query.StudentPage]
	Home       cqrs.QueryHandler[query.Home, domain.PracticeHome]
	Session    cqrs.QueryHandler[query.Session, domain.Session]
	AssetReach cqrs.QueryHandler[query.AssetReach, bool]
	Reminder   cqrs.QueryHandler[query.Reminder, query.Waiting]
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
			CopyList:    command.CopyListHandler{Service: service},
			ImportWords: command.ImportWordsHandler{Service: service},
			AddWord:     command.AddWordHandler{Service: service},
			UpdateWord:  command.UpdateWordHandler{Service: service},
			DeleteWord:  command.DeleteWordHandler{Service: service},
			BulkWords:   command.BulkWordsHandler{Service: service},
			AddClasses:  command.AddClassesHandler{Service: service},
			UpdateClass: command.UpdateClassHandler{Service: service},
			RemoveClass: command.RemoveClassHandler{Service: service},
			Review:      command.ReviewHandler{Service: service},
		},
		Queries: Queries{
			Lists:      query.ListsHandler{Service: service},
			GetList:    query.GetListHandler{Service: service},
			Words:      query.WordsHandler{Service: service},
			Stats:      query.StatsHandler{Service: service},
			Classes:    query.ClassesHandler{Service: service},
			Students:   query.StudentsHandler{Service: service},
			Home:       query.HomeHandler{Service: service},
			Session:    query.SessionHandler{Service: service},
			AssetReach: query.AssetReachHandler{Service: service},
			Reminder:   query.ReminderHandler{Service: service},
		},
		service: service,
	}
}

// WithRecordings lets a word be given a recording that recordings can read.
func (a *Application) WithRecordings(recordings ports.Recordings) *Application {
	a.service.Recordings = recordings
	return a
}

// WithLessons lets a student practise and grade within a flashcards lesson.
func (a *Application) WithLessons(lessons ports.Lessons) *Application {
	a.service.Lessons = lessons
	return a
}

// SetClock replaces the time source. Tests only.
func (a *Application) SetClock(now func() time.Time) { a.service.Now = now }
