-- +goose Up
-- The language of the texts the server and the guard write into the chat
-- (system notes, approval questions, status notes). Hungarian by default:
-- existing workspaces keep the texts they had.
ALTER TABLE workspace ADD COLUMN language text NOT NULL DEFAULT 'hu'
    CHECK (language IN ('hu', 'en'));

-- +goose Down
ALTER TABLE workspace DROP COLUMN language;
