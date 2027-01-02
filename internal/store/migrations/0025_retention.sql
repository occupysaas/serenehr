-- How long records are kept, in months. Without confirmed_at nobody has confirmed anything, and
-- nothing can be deleted.
CREATE TABLE retention_settings (
    one          boolean PRIMARY KEY DEFAULT true CHECK (one),
    confirmed_at timestamptz,
    confirmed_by uuid,
    preset       text CHECK (preset IN ('us', 'other')),
    version      integer NOT NULL DEFAULT 1,
    told         date, -- the day of the last message that something is due
    CHECK ((confirmed_at IS NULL) = (preset IS NULL))
);
INSERT INTO retention_settings DEFAULT VALUES;

CREATE TABLE retention_periods (
    kind        text NOT NULL CHECK (kind IN ('job', 'pay', 'timeOff', 'reviews', 'custom', 'voluntary', 'account', 'log', 'file')),
    category_id bigint REFERENCES employee_file_categories ON DELETE CASCADE,
    required    integer NOT NULL CHECK (required >= 0),
    kept        integer NOT NULL CHECK (kept >= required AND kept <= 1200),
    CHECK ((kind = 'file') = (category_id IS NOT NULL)),
    UNIQUE NULLS NOT DISTINCT (kind, category_id)
);
CREATE INDEX retention_periods_category ON retention_periods (category_id);

-- A new category starts with the periods of general or medical files, and one that becomes
-- medical gets the longer ones. Before the rules are confirmed there is nothing to copy.
CREATE FUNCTION retention_category() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO retention_periods (kind, category_id, required, kept)
    SELECT 'file', NEW.id, max(p.required), max(p.kept) FROM retention_periods p
    WHERE p.category_id = coalesce(
        (SELECT c.id FROM employee_file_categories c WHERE c.slug = CASE WHEN NEW.is_medical THEN 'medical' ELSE 'general' END AND c.id <> NEW.id),
        p.category_id)
    HAVING count(*) > 0
    ON CONFLICT (kind, category_id) DO UPDATE
    SET required = greatest(retention_periods.required, EXCLUDED.required), kept = greatest(retention_periods.kept, EXCLUDED.kept);
    RETURN NULL;
END $$;
CREATE TRIGGER retention_category AFTER INSERT ON employee_file_categories FOR EACH ROW EXECUTE FUNCTION retention_category();
CREATE TRIGGER retention_medical AFTER UPDATE ON employee_file_categories FOR EACH ROW
    WHEN (NEW.is_medical AND NOT OLD.is_medical) EXECUTE FUNCTION retention_category();

-- A file keeps the longest periods of all categories that it was ever in.
ALTER TABLE employee_files ADD COLUMN earlier bigint[] NOT NULL DEFAULT '{}';
CREATE FUNCTION retention_moved() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.earlier := ARRAY(SELECT DISTINCT x FROM unnest(OLD.earlier || OLD.category_id) x WHERE x <> NEW.category_id ORDER BY x);
    RETURN NEW;
END $$;
CREATE TRIGGER retention_moved BEFORE UPDATE OF category_id ON employee_files FOR EACH ROW
    WHEN (OLD.category_id <> NEW.category_id) EXECUTE FUNCTION retention_moved();

-- When a row was written here. Null is not known, for what was there before and what an import
-- brings. Then its own date counts.
CREATE FUNCTION made_here() RETURNS timestamptz LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN coalesce(current_setting('serenehr.importing', true), '') = '' THEN now() END
$$;
DO $$
DECLARE
    name text;
BEGIN
    FOREACH name IN ARRAY '{job_rows,pay_rows,status_rows,week_rows,custom_table_rows,custom_field_values}'::text[] LOOP
        EXECUTE format('ALTER TABLE %I ADD COLUMN made_at timestamptz', name);
        EXECUTE format('ALTER TABLE %I ALTER COLUMN made_at SET DEFAULT made_here()', name);
    END LOOP;
END $$;

-- Somebody whose name was scrubbed. Such a person left for good.
ALTER TABLE employees ADD COLUMN redacted_at timestamptz;

-- A hold keeps the records of some people, or of everybody, while a claim is open.
CREATE TABLE holds (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text NOT NULL CHECK (name <> ''),
    reason     text NOT NULL DEFAULT '',
    everybody  boolean NOT NULL DEFAULT false,
    created_by uuid REFERENCES users ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    ended_by   uuid REFERENCES users ON DELETE SET NULL,
    ended_at   timestamptz
);
CREATE TABLE hold_people (
    hold_id     bigint NOT NULL REFERENCES holds ON DELETE CASCADE,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    PRIMARY KEY (hold_id, employee_id)
);
CREATE INDEX hold_people_employee ON hold_people (employee_id);
CREATE FUNCTION on_hold(employee bigint) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT FROM holds h WHERE h.ended_at IS NULL
        AND (h.everybody OR EXISTS (SELECT FROM hold_people p WHERE p.hold_id = h.id AND p.employee_id = employee)))
$$;

-- Says whether an entry of the log may be deleted: it is older than the confirmed period, and
-- nobody in it is on hold.
CREATE FUNCTION log_may_go(at timestamptz, by uuid, about bigint[], of uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT log_may_go.at < now() - make_interval(months => p.kept) FROM retention_periods p, retention_settings s
            WHERE p.kind = 'log' AND s.confirmed_at IS NOT NULL), false)
        AND NOT EXISTS (SELECT FROM holds h WHERE h.ended_at IS NULL AND (h.everybody OR EXISTS (
            SELECT FROM hold_people p LEFT JOIN employees e ON e.id = p.employee_id
            WHERE p.hold_id = h.id AND (p.employee_id = ANY (about) OR e.user_id IN (by, of)))))
$$;
