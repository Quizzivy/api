-- +goose Up
-- A student is sent at most three notification emails on one of their own days
-- (T-V11.14). The rest are held by 'digest': never sent on their own, and closed
-- by the one email the next morning that lists them.
ALTER TABLE app.email_outbox
  DROP CONSTRAINT email_outbox_held_by_check,
  ADD CONSTRAINT email_outbox_held_by_check CHECK (held_by IN ('day', 'month', 'digest'));

-- +goose Down
UPDATE app.email_outbox SET held_by = NULL WHERE held_by = 'digest';
ALTER TABLE app.email_outbox
  DROP CONSTRAINT email_outbox_held_by_check,
  ADD CONSTRAINT email_outbox_held_by_check CHECK (held_by IN ('day', 'month'));
