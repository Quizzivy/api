package query

import (
	"context"
	"sort"
	"time"

	"quizzivy/internal/modules/gradebook/application/internal/support"
	"quizzivy/internal/modules/gradebook/domain"
)

// StudentGrades asks for StudentID's own grades (T-R9.5): through class
// ClassID when it is set, which must be one of theirs (else
// domain.ErrNotFound, as a missing class), newest first before Before.
type StudentGrades struct {
	StudentID string
	ClassID   string
	Before    *time.Time
	Limit     int
}

type StudentGradesHandler struct {
	*support.Service
}

func (h StudentGradesHandler) Handle(ctx context.Context, q StudentGrades) (domain.StudentGrades, error) {
	out := domain.StudentGrades{Classes: []domain.Class{}}
	limit := q.Limit
	if limit <= 0 {
		limit = domain.DefaultGradesLimit
	}
	limit = min(limit, domain.MaxGradesLimit)
	classes, err := h.Repo.MemberClasses(ctx, q.StudentID)
	if err != nil {
		return out, err
	}
	member := false
	for _, c := range classes {
		member = member || c.ID == q.ClassID
		if c.HasResults {
			out.Classes = append(out.Classes, c.Class)
		}
	}
	if q.ClassID != "" && !member {
		return out, domain.ErrNotFound
	}
	gq := domain.GradesQuery{StudentID: q.StudentID, ClassID: q.ClassID, Before: q.Before, Limit: limit, Now: h.Now()}
	if out.Items, err = h.Repo.GradeItems(ctx, gq); err != nil {
		return out, err
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		next := out.Items[limit-1].SubmittedAt
		out.NextBefore = &next
	}
	if out.Average, out.Skills, err = h.Repo.GradeSummary(ctx, gq); err != nil {
		return out, err
	}
	sort.Slice(out.Skills, func(i, j int) bool { return out.Skills[i].Skill < out.Skills[j].Skill })
	return out, nil
}
