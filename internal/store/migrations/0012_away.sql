ALTER TABLE company_settings
    -- Whether everyone who works here sees who is away, or only their team.
    ADD COLUMN away_everyone boolean NOT NULL DEFAULT false,
    -- Whether people can read it in their calendar app.
    ADD COLUMN away_feeds    boolean NOT NULL DEFAULT true;

-- The private address where a calendar app reads who is away. Each person has at most one.
CREATE TABLE away_feeds (
    user_id      uuid PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    secret_hash  bytea NOT NULL UNIQUE,
    -- With everyone whom the person sees, or only their own time off.
    team         boolean NOT NULL,
    language     text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON away_feeds FOR EACH ROW EXECUTE FUNCTION log_change('', '', 'user_id');
