package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/visibility"
)

// Followed implements domain.Repository.
func (p *Postgres) Followed(ctx context.Context, scope access.Scope, follow domain.Follow) (domain.Followed, error) {
	var followed domain.Followed
	readable, err := db.Exists(ctx, p, `SELECT 1 FROM app.courses k WHERE k.id = $1::uuid AND k.deleted_at IS NULL AND `+
		visibility.CourseAccess("k", 2, 3)+` IS NOT NULL`, follow.CourseID, scope.All, opt.String(scope.UserID))
	if err != nil {
		return followed, fmt.Errorf("courses: course to follow: %w", err)
	}
	if !readable {
		return followed, domain.ErrCourseNotFound
	}
	var takings []domain.Taking
	followed.Classes, err = db.QueryMany(ctx, p, `SELECT c.id::text, c.name, c.archived_at IS NOT NULL, cc.starts_on, cc.assigned_at, cc.pace, cc.started_units
		  FROM app.course_classes cc JOIN app.classes c ON c.id = cc.class_id AND c.id IN `+visibility.TaughtClassIDs(2)+`
		 WHERE cc.course_id = $1::uuid AND ($3::uuid IS NULL OR c.id = $3::uuid)
		 ORDER BY c.archived_at IS NOT NULL, c.name, c.id`, []any{follow.CourseID, opt.String(scope.UserID), opt.String(follow.ClassID)},
		func(rows pgx.Rows) (domain.FollowedClass, error) {
			var class domain.FollowedClass
			var taking domain.Taking
			var starts time.Time
			err := rows.Scan(&class.Class.ID, &class.Class.Name, &class.Archived, &starts, &taking.AssignedAt, &taking.Pace, &taking.StartedUnits)
			taking.StartsOn = domain.DateOf(starts)
			class.StartsOn, class.Pace = taking.StartsOn, taking.Pace
			takings = append(takings, taking)
			return class, err
		})
	if err != nil {
		return followed, fmt.Errorf("courses: classes to follow: %w", err)
	}
	if follow.ClassID != "" && len(followed.Classes) == 0 {
		return followed, domain.ErrClassNotFound
	}
	outlines, err := outlinesOf(ctx, p, []string{follow.CourseID})
	if err != nil {
		return followed, err
	}
	followed.Units = outlines[follow.CourseID]
	byClass := make(map[string]int, len(followed.Classes))
	classIDs := make([]string, len(followed.Classes))
	for i, class := range followed.Classes {
		byClass[class.Class.ID], classIDs[i] = i, class.Class.ID
	}
	return followed, p.fillFollowers(ctx, follow, classIDs, func(class string, one domain.Follower) {
		i := byClass[class]
		zone, finished := one.Taking.Zone, one.Taking.Finished
		one.Taking = takings[i]
		one.Taking.Zone, one.Taking.Finished = zone, finished
		followed.Classes[i].Students = append(followed.Classes[i].Students, one)
	})
}

func (p *Postgres) fillFollowers(ctx context.Context, follow domain.Follow, classIDs []string, add func(classID string, one domain.Follower)) error {
	type member struct {
		class string
		domain.Follower
	}
	members, err := db.QueryMany(ctx, p, `SELECT m.class_id::text, p.id::text, `+personName+` AS name, m.joined_at, coalesce(p.time_zone, '')
		  FROM app.class_members m JOIN app.users p ON p.id = m.user_id AND p.disabled_at IS NULL AND `+visibility.StudentLike("p")+`
		 WHERE m.class_id = ANY($1::uuid[]) AND ($2 = '' OR `+matches(personName, 2)+`) ORDER BY name, p.id`, []any{classIDs, db.EscapeLike(follow.Query)}, func(rows pgx.Rows) (member, error) {
		var one member
		var zone string
		err := rows.Scan(&one.class, &one.Student.ID, &one.Student.Name, &one.JoinedAt, &zone)
		one.Taking.Zone = domain.ZoneOf(zone)
		return one, err
	})
	if err != nil {
		return fmt.Errorf("courses: students to follow: %w", err)
	}
	ids := make([]string, len(members))
	for i, one := range members {
		ids[i] = one.Student.ID
	}
	finished, err := finishedBy(ctx, p, ids, []string{follow.CourseID})
	if err != nil {
		return err
	}
	for _, one := range members {
		one.Taking.Finished = finished[one.Student.ID]
		add(one.class, one.Follower)
	}
	return nil
}
