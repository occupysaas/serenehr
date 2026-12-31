-- What a list shows, under a name. It never has people or their values: whoever opens it gets
-- what they may see themselves.
CREATE TABLE saved_lists (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id   uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    name       text NOT NULL CHECK (name <> ''),
    -- Everyone who can open reports sees it.
    shared     boolean NOT NULL,
    choices    jsonb NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX saved_lists_owner ON saved_lists (owner_id);
-- Without the name of the list, which can be private.
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON saved_lists FOR EACH ROW EXECUTE FUNCTION log_change('', '', '');

-- An entry about a file has everyone in it, and the names of its fields.
ALTER TABLE log DROP CONSTRAINT log_action_check;
ALTER TABLE log ADD CONSTRAINT log_action_check CHECK (action IN ('add', 'change', 'remove', 'view', 'export'));
