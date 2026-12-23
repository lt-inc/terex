-- +goose Up
ALTER TABLE accounts ADD COLUMN quedula_visibility text NOT NULL DEFAULT 'private'
  CHECK (quedula_visibility IN ('public','private'));

-- Snapshot the channel default when scheduling an ordinary job. The existing
-- destination trigger pins explicit Twitch settings first. Never override an
-- editor or manual choice, or change the visibility of an existing post.
-- +goose StatementBegin
CREATE FUNCTION set_quedula_visibility() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.platform='tiktok' AND COALESCE(NEW.metadata->>'visibility','')='' THEN
  NEW.metadata=COALESCE(NEW.metadata,'{}'::jsonb)||jsonb_build_object('visibility',
    COALESCE((SELECT quedula_visibility FROM accounts WHERE id=NEW.account_id AND quedula_owner IS NOT NULL),'private'));
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER publications_quedula_visibility BEFORE INSERT ON publications FOR EACH ROW EXECUTE FUNCTION set_quedula_visibility();

-- +goose Down
DROP TRIGGER publications_quedula_visibility ON publications;
DROP FUNCTION set_quedula_visibility();
ALTER TABLE accounts DROP COLUMN quedula_visibility;
