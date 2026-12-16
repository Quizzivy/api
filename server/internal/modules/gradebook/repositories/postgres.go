// Package repositories reads the gradebook from the results other modules
// write. It never writes, and it never orders by an attempt's final_score,
// a virtual column (AGENTS).
package repositories

import (
	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/platform/db"
)

type Postgres struct{ db.Repository }

func NewPostgres(dbx db.Context) *Postgres { return &Postgres{Repository: db.NewRepository(dbx)} }

var _ domain.Repository = (*Postgres)(nil)
