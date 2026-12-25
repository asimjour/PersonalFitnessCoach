-- +goose Up
-- +goose StatementBegin

ALTER TABLE videos
  ADD CONSTRAINT videos_content_type_check
  CHECK (content_type IN ('video/mp4', 'video/quicktime'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE videos
  DROP CONSTRAINT IF EXISTS videos_content_type_check;

-- +goose StatementEnd
