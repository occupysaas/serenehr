-- Who changed what, and who opened sensitive fields of others. It has names of fields and no
-- values, because nothing here can be corrected or removed.
CREATE TABLE log (
    id        bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at        timestamptz NOT NULL DEFAULT now(),
    -- The account that did it. Empty for what the server did or someone did on its command
    -- line. No references here, so that entries outlive what they are about.
    user_id   uuid,
    action    text NOT NULL CHECK (action IN ('add', 'change', 'remove', 'view')),
    -- The table that changed, or empty for a view.
    subject   text NOT NULL,
    employees bigint[] NOT NULL,
    account   uuid,
    -- The name of what isn't a person, such as a role.
    label     text NOT NULL DEFAULT '',
    fields    text[] NOT NULL
);
CREATE INDEX log_employees ON log USING gin (employees);
CREATE INDEX log_user ON log (user_id, id);

CREATE FUNCTION log_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'The log can''t be changed.';
END $$;
CREATE TRIGGER log_is_final BEFORE UPDATE OR DELETE OR TRUNCATE ON log FOR EACH STATEMENT EXECUTE FUNCTION log_is_final();

-- The server says who asks, for each connection that it uses: see store.As.
CREATE FUNCTION log_user() RETURNS uuid LANGUAGE sql STABLE AS $$ SELECT nullif(current_setting('serenehr.user', true), '')::uuid $$;

-- Writes an entry for a row. The arguments are the columns with the employee, the name and
-- the account that it is about, or '' without one.
CREATE FUNCTION log_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    was     jsonb := '{}';
    became  jsonb := '{}';
    row     jsonb;
    title   text;
    changed text[];
BEGIN
    IF TG_TABLE_NAME = 'photos' THEN
        -- Without the picture itself, which is large.
        IF TG_OP <> 'INSERT' THEN was := jsonb_build_object('employee_id', OLD.employee_id, 'version', OLD.version); END IF;
        IF TG_OP <> 'DELETE' THEN became := jsonb_build_object('employee_id', NEW.employee_id, 'version', NEW.version); END IF;
    ELSE
        IF TG_OP <> 'INSERT' THEN was := to_jsonb(OLD); END IF;
        IF TG_OP <> 'DELETE' THEN became := to_jsonb(NEW); END IF;
    END IF;
    row := was || became;
    SELECT coalesce(array_agg(key ORDER BY key), '{}') INTO changed FROM jsonb_object_keys(row) key
    WHERE key <> ALL ('{id,number,created_at,created_by,changed_at,updated_at,archived_at,last_used_at}') AND key <> TG_ARGV[0]
        AND nullif(was ->> key, '') IS DISTINCT FROM nullif(became ->> key, '')
        AND (TG_OP <> 'INSERT' OR became ->> key NOT IN ('false', '[]'));
    IF TG_OP = 'UPDATE' AND changed = '{}' THEN
        RETURN NULL;
    END IF;
    title := CASE WHEN TG_ARGV[1] <> '' THEN row ->> TG_ARGV[1] END;
    IF TG_TABLE_NAME = 'role_members' THEN
        SELECT name INTO title FROM roles WHERE id = (row ->> 'role_id')::bigint;
        -- The entry about the role itself says that it is gone.
        IF title IS NULL THEN
            RETURN NULL;
        END IF;
    END IF;
    INSERT INTO log (user_id, action, subject, employees, account, label, fields) VALUES (
        log_user(), CASE TG_OP WHEN 'INSERT' THEN 'add' WHEN 'UPDATE' THEN 'change' ELSE 'remove' END, TG_TABLE_NAME,
        CASE WHEN TG_ARGV[0] <> '' THEN ARRAY[(row ->> TG_ARGV[0])::bigint] ELSE '{}' END,
        CASE WHEN TG_ARGV[2] <> '' THEN (row ->> TG_ARGV[2])::uuid END,
        coalesce(title, ''), CASE WHEN TG_OP = 'DELETE' THEN '{}' ELSE changed END);
    RETURN NULL;
END $$;

-- One entry for all the access that changed in a role, not one for each field.
CREATE FUNCTION log_role_access() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO log (user_id, action, subject, employees, label, fields)
    SELECT log_user(), 'change', 'role_access', '{}', r.name, array_agg(c.scope || '.' || c.field ORDER BY c.scope, c.field)
    FROM changed c JOIN roles r ON r.id = c.role_id GROUP BY r.id, r.name;
    RETURN NULL;
END $$;
CREATE TRIGGER log_added AFTER INSERT ON role_access REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION log_role_access();
CREATE TRIGGER log_changed AFTER UPDATE ON role_access REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION log_role_access();
CREATE TRIGGER log_removed AFTER DELETE ON role_access REFERENCING OLD TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION log_role_access();

CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON employees FOR EACH ROW EXECUTE FUNCTION log_change('id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON job_rows FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON pay_rows FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON status_rows FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON week_rows FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON time_off_assignments FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON time_off_entries FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
-- A photo has a row for each size.
CREATE TRIGGER log_change AFTER INSERT OR UPDATE ON photos FOR EACH ROW WHEN (NEW.size = 'original') EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_removed AFTER DELETE ON photos FOR EACH ROW WHEN (OLD.size = 'original') EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON list_options FOR EACH ROW EXECUTE FUNCTION log_change('', 'name', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON directory_fields FOR EACH ROW EXECUTE FUNCTION log_change('', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON company_settings FOR EACH ROW EXECUTE FUNCTION log_change('', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON holidays FOR EACH ROW EXECUTE FUNCTION log_change('', 'name', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON time_off_types FOR EACH ROW EXECUTE FUNCTION log_change('', 'name', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON time_off_policies FOR EACH ROW EXECUTE FUNCTION log_change('', 'name', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON roles FOR EACH ROW EXECUTE FUNCTION log_change('', 'name', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON role_members FOR EACH ROW EXECUTE FUNCTION log_change('', '', 'user_id');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON users FOR EACH ROW EXECUTE FUNCTION log_change('', '', 'id');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON api_tokens FOR EACH ROW EXECUTE FUNCTION log_change('', 'name', 'user_id');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON oidc_links FOR EACH ROW EXECUTE FUNCTION log_change('', '', 'user_id');
