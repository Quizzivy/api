package repositories

import "quizzivy/internal/modules/vocabulary/domain"

func audited(action, entity, alias, diff, from string) string {
	return `INSERT INTO app.audit_log (actor_user_id, action, entity, entity_id, occurred_at, ip, user_agent, diff)
	  SELECT $1::uuid, '` + action + `', '` + entity + `', ` + alias + `.id, $2, $3::inet, $4, ` + diff + ` FROM ` + from
}

func changedPairs(values string) string {
	return `(SELECT jsonb_object_agg(v.field, jsonb_build_object('old', v.was, 'new', v.became))
	   FROM (VALUES ` + values + `) v(field, was, became) WHERE v.was IS DISTINCT FROM v.became)`
}

func writeArgs(w domain.Write, rest ...any) []any {
	return append([]any{w.ID, w.Now, w.IPValue(), w.UserAgentValue()}, rest...)
}
