-- Employee files stored in categories, with medical categories isolated from wildcard '*'
-- access and raw bytes stored in PostgreSQL so a single backup includes all files.
CREATE TABLE employee_file_categories (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug       text NOT NULL CHECK (slug <> ''),
    name       text NOT NULL CHECK (name <> ''),
    is_medical boolean NOT NULL DEFAULT false,
    -- Whether it ever was, because the log keeps the entries from that time.
    was_medical boolean NOT NULL DEFAULT false,
    archived   boolean NOT NULL DEFAULT false,
    position   int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX employee_file_categories_slug_key ON employee_file_categories (lower(slug));
CREATE UNIQUE INDEX employee_file_categories_name_key ON employee_file_categories (lower(name));

INSERT INTO employee_file_categories (slug, name, is_medical, position) VALUES
    ('onboarding', 'Onboarding & Offer Letters', false, 10),
    ('tax', 'Tax Forms (W-4)', false, 20),
    ('work-authorization', 'Work Authorization (I-9)', false, 30),
    ('performance', 'Reviews & Performance', false, 40),
    ('policies', 'Signed Policies & Handbooks', false, 50),
    ('general', 'General Personnel Files', false, 60),
    ('medical', 'Medical & Accommodations', true, 70);

CREATE TABLE employee_files (
    id                  bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id         bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    category_id         bigint NOT NULL REFERENCES employee_file_categories ON DELETE RESTRICT,
    name                text NOT NULL CHECK (name <> ''),
    original_name       text NOT NULL CHECK (original_name <> ''),
    size_bytes          bigint NOT NULL CHECK (size_bytes > 0),
    share_with_employee boolean NOT NULL DEFAULT false,
    created_by          uuid REFERENCES users ON DELETE SET NULL,
    created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX employee_files_emp_cat ON employee_files (employee_id, category_id, id);

-- Raw file bytes live in a separate table with NO log_change trigger, because turning a
-- 25 MiB bytea row into JSON inside a trigger would be slow and large. employee_files
-- carries all audited metadata.
CREATE TABLE employee_file_blobs (
    file_id bigint PRIMARY KEY REFERENCES employee_files ON DELETE CASCADE,
    data    bytea NOT NULL,
    sha256  text NOT NULL CHECK (sha256 <> '')
);
-- Not compressed, so that a download can read one piece without unpacking the whole file.
ALTER TABLE employee_file_blobs ALTER COLUMN data SET STORAGE EXTERNAL;

CREATE FUNCTION log_file_category_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    was     jsonb := '{}';
    became  jsonb := '{}';
    row     jsonb;
    changed text[];
    cat_id  bigint;
BEGIN
    IF TG_OP <> 'INSERT' THEN was := to_jsonb(OLD); END IF;
    IF TG_OP <> 'DELETE' THEN became := to_jsonb(NEW); END IF;
    row := was || became;
    SELECT coalesce(array_agg(key ORDER BY key), '{}') INTO changed
    FROM jsonb_object_keys(row) key
    WHERE key <> ALL ('{id,created_at,was_medical}')
        AND nullif(was ->> key, '') IS DISTINCT FROM nullif(became ->> key, '')
        AND (TG_OP <> 'INSERT' OR became ->> key NOT IN ('false', '[]'));
    IF TG_OP = 'UPDATE' AND changed = '{}' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        cat_id := OLD.id;
    ELSE
        cat_id := NEW.id;
    END IF;
    INSERT INTO log (user_id, action, subject, employees, label, fields) VALUES (
        log_user(),
        CASE TG_OP WHEN 'INSERT' THEN 'add' WHEN 'UPDATE' THEN 'change' ELSE 'remove' END,
        'employee_file_categories',
        '{}',
        coalesce(row ->> 'name', ''),
        CASE WHEN TG_OP = 'DELETE' THEN ARRAY['fileCategory:' || cat_id::text]
             ELSE changed || ARRAY['fileCategory:' || cat_id::text] END
    );
    RETURN NULL;
END $$;

CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON employee_file_categories
    FOR EACH ROW EXECUTE FUNCTION log_file_category_change();

-- File names can contain medical information (e.g. "Surgery letter.pdf") and log entries
-- can't be corrected or removed. Record only the category name and the file's id, never
-- the file name itself. Every action records fileCategory:<id> in fields (both categories
-- on a move) so SQL log queries can omit medical entries for viewers without access.
CREATE FUNCTION log_employee_file_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    was        jsonb := '{}';
    became     jsonb := '{}';
    row        jsonb;
    cat_id     bigint;
    cat_name   text;
    file_id    bigint;
    emp_id     bigint;
    changed    text[];
    cat_fields text[];
BEGIN
    IF TG_OP <> 'INSERT' THEN was := to_jsonb(OLD); END IF;
    IF TG_OP <> 'DELETE' THEN became := to_jsonb(NEW); END IF;
    row := was || became;
    SELECT coalesce(array_agg(key ORDER BY key), '{}') INTO changed
    FROM jsonb_object_keys(row) key
    WHERE key <> ALL ('{id,employee_id,created_at,created_by,size_bytes,original_name}')
        AND nullif(was ->> key, '') IS DISTINCT FROM nullif(became ->> key, '')
        AND (TG_OP <> 'INSERT' OR became ->> key NOT IN ('false', '[]'));
    IF TG_OP = 'UPDATE' AND changed = '{}' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        cat_id := OLD.category_id;
        file_id := OLD.id;
        emp_id := OLD.employee_id;
        cat_fields := ARRAY['fileCategory:' || OLD.category_id::text];
    ELSIF TG_OP = 'UPDATE' AND OLD.category_id <> NEW.category_id THEN
        cat_id := NEW.category_id;
        file_id := NEW.id;
        emp_id := NEW.employee_id;
        cat_fields := ARRAY['fileCategory:' || OLD.category_id::text, 'fileCategory:' || NEW.category_id::text];
    ELSE
        cat_id := NEW.category_id;
        file_id := NEW.id;
        emp_id := NEW.employee_id;
        cat_fields := ARRAY['fileCategory:' || NEW.category_id::text];
    END IF;
    SELECT name INTO cat_name FROM employee_file_categories WHERE id = cat_id;
    INSERT INTO log (user_id, action, subject, employees, label, fields) VALUES (
        log_user(),
        CASE TG_OP WHEN 'INSERT' THEN 'add' WHEN 'UPDATE' THEN 'change' ELSE 'remove' END,
        'employee_files',
        ARRAY[emp_id],
        coalesce(cat_name, 'category ' || cat_id::text) || ' #' || file_id::text,
        CASE WHEN TG_OP = 'DELETE' THEN cat_fields ELSE changed || cat_fields END
    );
    RETURN NULL;
END $$;

CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON employee_files
    FOR EACH ROW EXECUTE FUNCTION log_employee_file_change();
