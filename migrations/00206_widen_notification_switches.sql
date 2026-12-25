-- +goose Up

-- T-V11.5: three more switches. assignment.opened takes over from
-- assignment.due_soon the notices of a test that opened, moved or was given
-- more time; session.changed (T-V11.4) is a student's, for the email of a
-- class's session cancelled, moved or added; content.shared is the teacher's
-- "Work with colleagues", whose emails had no switch. The check 00198 left is
-- replaced under its name, NOT VALID then VALIDATE, as 00170 does and for its
-- reasons.
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.notification_preferences DROP CONSTRAINT notification_preferences_event_check;
ALTER TABLE app.notification_preferences
  ADD CONSTRAINT notification_preferences_event_check CHECK (event IN (
    'attempt.submitted', 'attempt.flagged', 'assignment.closing', 'assignment.opened', 'assignment.due_soon', 'result.ready',
    'message.received', 'session.changed', 'content.shared', 'summary.weekly', 'practice.reminder')) NOT VALID;
ALTER TABLE app.notification_preferences VALIDATE CONSTRAINT notification_preferences_event_check;

-- Until now assignment.due_soon governed what assignment.opened does, so
-- somebody who turned it off asked not to be told of either.
INSERT INTO app.notification_preferences (user_id, event, in_app, email)
SELECT user_id, 'assignment.opened', in_app, email
  FROM app.notification_preferences
 WHERE event = 'assignment.due_soon';

-- +goose Down
SET LOCAL lock_timeout = '5s';

-- The three switches are reconstructible defaults: without its row each reads
-- as on again, and assignment.due_soon governs assignment.opened's notices.
DELETE FROM app.notification_preferences WHERE event IN ('assignment.opened', 'session.changed', 'content.shared');
ALTER TABLE app.notification_preferences DROP CONSTRAINT notification_preferences_event_check;
ALTER TABLE app.notification_preferences
  ADD CONSTRAINT notification_preferences_event_check CHECK (event IN (
    'attempt.submitted', 'attempt.flagged', 'assignment.closing', 'assignment.due_soon', 'result.ready',
    'message.received', 'summary.weekly', 'practice.reminder')) NOT VALID;
ALTER TABLE app.notification_preferences VALIDATE CONSTRAINT notification_preferences_event_check;
