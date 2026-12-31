-- Custom fields and custom tables defined by administrators without code.
-- Standard fields occupy IDs 1..999; custom fields and custom table columns share a sequence
-- starting at 10000 so IDs and prefixed names never clash and are never reused after archiving.
CREATE SEQUENCE custom_field_id_seq START WITH 10000;

CREATE TABLE custom_fields (
    id            integer PRIMARY KEY DEFAULT nextval('custom_field_id_seq') CHECK (id >= 10000),
    name          text NOT NULL CHECK (name ~ '^custom_[a-z0-9][a-z0-9_]{0,63}$'),
    label         text NOT NULL CHECK (label <> ''),
    type          text NOT NULL CHECK (type IN (
        'text', 'textarea', 'list', 'multilist', 'checkbox', 'dollar',
        'date', 'int', 'percentage', 'phone', 'state', 'employee', 'email', 'url'
    )),
    section_group text NOT NULL DEFAULT 'custom' CHECK (section_group IN (
        'custom', 'name', 'employment', 'contact', 'personal', 'address'
    )),
    tab_id        integer NOT NULL DEFAULT 1,
    section_id    integer NOT NULL DEFAULT 1,
    required      boolean NOT NULL DEFAULT false,
    -- Sensitive unless an administrator explicitly clears it.
    sensitive     boolean NOT NULL DEFAULT true,
    position      integer NOT NULL DEFAULT 0,
    archived      boolean NOT NULL DEFAULT false,
    archived_at   timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);
-- Covers archived rows so archived canonical names are never reused.
CREATE UNIQUE INDEX custom_fields_name_key ON custom_fields (lower(name));

-- Per-employee values for standalone custom fields. Empty values are omitted (row deleted).
-- For list fields, value holds list_options.id::text.
-- For multilist fields, value holds a JSON array of list_options.id strings.
-- For employee fields, value holds employees.id::text.
-- For dollar fields, value holds "<amount> <CURRENCY>", e.g. "500.00 USD".
CREATE TABLE custom_field_values (
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    field_id    integer NOT NULL REFERENCES custom_fields ON DELETE CASCADE,
    value       text NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (employee_id, field_id)
);
CREATE INDEX custom_field_values_field ON custom_field_values (field_id);

-- Custom tables: either dated rows ('history') or undated item rows ('grid').
CREATE TABLE custom_tables (
    id             integer GENERATED ALWAYS AS IDENTITY (START WITH 10000) PRIMARY KEY,
    name           text NOT NULL CHECK (name ~ '^custom_table_[a-z0-9][a-z0-9_]{0,63}$'),
    label          text NOT NULL CHECK (label <> ''),
    kind           text NOT NULL CHECK (kind IN ('grid', 'history')),
    tab_id         integer NOT NULL DEFAULT 1,
    sort_direction text NOT NULL DEFAULT 'asc' CHECK (sort_direction IN ('asc', 'desc')),
    allow_edits    boolean NOT NULL DEFAULT true,
    position       integer NOT NULL DEFAULT 0,
    archived       boolean NOT NULL DEFAULT false,
    archived_at    timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX custom_tables_name_key ON custom_tables (lower(name));

CREATE TABLE custom_table_fields (
    id          integer PRIMARY KEY DEFAULT nextval('custom_field_id_seq') CHECK (id >= 10000),
    table_id    integer NOT NULL REFERENCES custom_tables ON DELETE CASCADE,
    name        text NOT NULL CHECK (name ~ '^custom_[a-z0-9][a-z0-9_]{0,63}$'),
    alias       text NOT NULL CHECK (alias ~ '^[a-zA-Z][a-zA-Z0-9_]{0,63}$' AND lower(alias) NOT IN ('id', 'employeeid', 'date')),
    label       text NOT NULL CHECK (label <> ''),
    type        text NOT NULL CHECK (type IN (
        'text', 'textarea', 'list', 'multilist', 'checkbox', 'dollar',
        'date', 'int', 'percentage', 'phone', 'state', 'employee'
    )),
    required    boolean NOT NULL DEFAULT false,
    sensitive   boolean NOT NULL DEFAULT true,
    sort_field  boolean NOT NULL DEFAULT false,
    display     boolean NOT NULL DEFAULT true,
    summarize   text NOT NULL DEFAULT 'none' CHECK (summarize IN ('none', 'total', 'average')),
    position    integer NOT NULL DEFAULT 0,
    archived    boolean NOT NULL DEFAULT false,
    archived_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX custom_table_fields_name_key ON custom_table_fields (lower(name));
CREATE UNIQUE INDEX custom_table_fields_alias_key ON custom_table_fields (table_id, lower(alias));
CREATE INDEX custom_table_fields_table ON custom_table_fields (table_id, position, id);

CREATE TABLE custom_table_rows (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    table_id    integer NOT NULL REFERENCES custom_tables ON DELETE CASCADE,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    -- Required for history tables, NULL for grid tables.
    starts      date,
    values      jsonb NOT NULL DEFAULT '{}',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX custom_table_rows_emp ON custom_table_rows (table_id, employee_id, starts DESC NULLS LAST, id DESC);

-- Audit log triggers: record custom field and table names, never field values.
CREATE FUNCTION log_custom_field_value() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    row       custom_field_values := CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
    fieldname text;
BEGIN
    IF TG_OP = 'UPDATE' AND OLD.value IS NOT DISTINCT FROM NEW.value THEN
        RETURN NULL;
    END IF;
    SELECT name INTO fieldname FROM custom_fields WHERE id = row.field_id;
    IF fieldname IS NULL THEN
        RETURN NULL;
    END IF;
    INSERT INTO log (user_id, action, subject, employees, fields) VALUES (
        log_user(),
        'change',
        'employees',
        ARRAY[row.employee_id],
        ARRAY[fieldname]
    );
    RETURN NULL;
END $$;
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON custom_field_values
    FOR EACH ROW EXECUTE FUNCTION log_custom_field_value();

CREATE FUNCTION log_custom_table_row() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    row       custom_table_rows := CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
    tablename text;
    was       jsonb := '{}';
    became    jsonb := '{}';
    changed   text[] := '{}';
BEGIN
    SELECT name INTO tablename FROM custom_tables WHERE id = row.table_id;
    IF tablename IS NULL THEN
        RETURN NULL;
    END IF;
    IF TG_OP <> 'INSERT' THEN was := coalesce(OLD.values, '{}'); END IF;
    IF TG_OP <> 'DELETE' THEN became := coalesce(NEW.values, '{}'); END IF;

    IF TG_OP <> 'DELETE' THEN
        SELECT coalesce(array_agg(DISTINCT coalesce(ctf.name, k) ORDER BY coalesce(ctf.name, k)), '{}')
        INTO changed
        FROM jsonb_object_keys(was || became) k
        LEFT JOIN custom_table_fields ctf ON ctf.table_id = row.table_id AND ctf.alias = k
        WHERE nullif(was ->> k, '') IS DISTINCT FROM nullif(became ->> k, '');

        IF (TG_OP = 'INSERT' AND NEW.starts IS NOT NULL)
           OR (TG_OP = 'UPDATE' AND OLD.starts IS DISTINCT FROM NEW.starts) THEN
            changed := array_prepend('date', changed);
        END IF;

        IF TG_OP = 'UPDATE' AND cardinality(changed) = 0 THEN
            RETURN NULL;
        END IF;
    END IF;

    INSERT INTO log (user_id, action, subject, employees, fields) VALUES (
        log_user(),
        CASE TG_OP WHEN 'INSERT' THEN 'add' WHEN 'UPDATE' THEN 'change' ELSE 'remove' END,
        tablename,
        ARRAY[row.employee_id],
        changed
    );
    RETURN NULL;
END $$;
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON custom_table_rows
    FOR EACH ROW EXECUTE FUNCTION log_custom_table_row();

CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON custom_fields
    FOR EACH ROW EXECUTE FUNCTION log_change('', 'label', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON custom_tables
    FOR EACH ROW EXECUTE FUNCTION log_change('', 'label', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON custom_table_fields
    FOR EACH ROW EXECUTE FUNCTION log_change('', 'label', '');
