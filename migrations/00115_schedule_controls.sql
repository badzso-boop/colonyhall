-- +goose Up
-- Round #109: schedules can be paused and resumed in addition to active/done/canceled.
ALTER TABLE schedule
    ADD CONSTRAINT schedule_state_check CHECK (state IN ('active', 'paused', 'done', 'canceled'));

-- +goose Down
ALTER TABLE schedule DROP CONSTRAINT IF EXISTS schedule_state_check;
