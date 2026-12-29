-- +goose NO TRANSACTION
-- +goose Up
ALTER TYPE session_status ADD VALUE IF NOT EXISTS 'proposed';

-- +goose Down
-- PostgreSQL does not support dropping an enum value in place; leave the value unused on Down.
SELECT 1;
