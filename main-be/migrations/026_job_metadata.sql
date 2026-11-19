-- +goose Up
-- Publication metadata a job brings with its video (story-engine: title, description with the
-- picture attribution, hashtags). Empty = the pipeline names the clip as before.
ALTER TABLE jobs ADD COLUMN meta_title TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN meta_description TEXT NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN meta_hashtags TEXT[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE jobs DROP COLUMN meta_hashtags;
ALTER TABLE jobs DROP COLUMN meta_description;
ALTER TABLE jobs DROP COLUMN meta_title;
