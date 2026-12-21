-- +goose Up

-- The owner check of retention-sweep's accounts step and anonymize-user
-- (retention.OwnsContent) counts word lists and courses since T-R10.8a, as it
-- counts the question sets 00168 grants it: a teacher who owns only a word list
-- or only a course is skipped and reported like any other owner. The role reads
-- the owner column and nothing else of either table.
GRANT SELECT (owner_id) ON app.word_lists, app.courses TO quizzivy_maintenance;

-- +goose Down

REVOKE SELECT (owner_id) ON app.word_lists, app.courses FROM quizzivy_maintenance;
