package command

import (
	"context"
	"time"

	"quizzivy/internal/modules/timetable/application/internal/support"
	"quizzivy/internal/modules/timetable/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/content"
)

// EndSeries makes LastDate the last day series SeriesID meets, for Actor, and
// deletes its per-date rows after it that it does not keep (moved to before
// then, or with attendance). On a series that has not begun, a LastDate
// before its first date removes it, and the answer is nil. An occurrence
// starting after LastDate with attendance fails with domain.ErrHasAttendance
// and nothing changes. A LastDate before yesterday in the series' zone, after
// its current last date, or more than 731 days after its first date fails
// with a *validation.Error naming lastDate. One session_series.ended audit
// row. With Notify the class is told, with Note, which is kept nowhere else.
type EndSeries struct {
	Actor    actor.Actor
	SeriesID string
	LastDate time.Time
	Note     *string
	Notify   bool
}

type EndSeriesHandler struct {
	*support.Service
}

func (h EndSeriesHandler) Handle(ctx context.Context, cmd EndSeries) (*domain.Series, error) {
	var c content.Composer
	note := domain.Text(&c, "note", cmd.Note, domain.MaxNote)
	if err := c.Err(); err != nil {
		return nil, err
	}
	now := h.Now()
	ended, err := h.Repo.EndSeries(ctx, cmd.Actor.Scope, cmd.SeriesID, func(s domain.Series) (domain.Ending, error) {
		return s.EndOn(cmd.LastDate, domain.Today(now, s.Location()))
	}, h.WriterOf(cmd.Actor, domain.Telling{Notify: cmd.Notify, Note: note}))
	if err != nil {
		return nil, err
	}
	h.TellClass(ctx, ended.NoticeID)
	return ended.Series, nil
}
