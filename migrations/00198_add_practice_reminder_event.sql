-- +goose Up

-- T-R10.6: the eighth switch, practice.reminder (the student's daily practice
-- reminder, in the app only). The check 00170 left is replaced under its name,
-- NOT VALID then VALIDATE, as 00170 does and for its reasons.
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.notification_preferences DROP CONSTRAINT notification_preferences_event_check;
ALTER TABLE app.notification_preferences
  ADD CONSTRAINT notification_preferences_event_check CHECK (event IN (
    'attempt.submitted', 'attempt.flagged', 'assignment.closing', 'assignment.due_soon', 'result.ready',
    'message.received', 'summary.weekly', 'practice.reminder')) NOT VALID;
ALTER TABLE app.notification_preferences VALIDATE CONSTRAINT notification_preferences_event_check;

-- +goose Down
SET LOCAL lock_timeout = '5s';

-- A saved practice.reminder switch is a reconstructible default: without the
-- row the switch reads as on again.
DELETE FROM app.notification_preferences WHERE event = 'practice.reminder';
ALTER TABLE app.notification_preferences DROP CONSTRAINT notification_preferences_event_check;
ALTER TABLE app.notification_preferences
  ADD CONSTRAINT notification_preferences_event_check CHECK (event IN (
    'attempt.submitted', 'attempt.flagged', 'assignment.closing', 'assignment.due_soon', 'result.ready',
    'message.received', 'summary.weekly')) NOT VALID;
ALTER TABLE app.notification_preferences VALIDATE CONSTRAINT notification_preferences_event_check;
