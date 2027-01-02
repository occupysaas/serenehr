-- How long records are kept, in months. Without confirmed_at nobody has confirmed anything, and
-- nothing can be deleted.
CREATE TABLE retention_settings (
    one          boolean PRIMARY KEY DEFAULT true CHECK (one),
    confirmed_at timestamptz,
    confirmed_by uuid REFERENCES users ON DELETE SET NULL,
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
    -- Whoever looks at the rules now has to look again before changing them.
    IF FOUND THEN
        UPDATE retention_settings SET version = version + 1;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER retention_category AFTER INSERT ON employee_file_categories FOR EACH ROW EXECUTE FUNCTION retention_category();
CREATE TRIGGER retention_medical AFTER UPDATE ON employee_file_categories FOR EACH ROW
    WHEN (NEW.is_medical AND NOT OLD.is_medical) EXECUTE FUNCTION retention_category();

-- A file keeps the longest periods of all categories that it was ever in.
ALTER TABLE employee_files ADD COLUMN earlier bigint[] NOT NULL DEFAULT '{}';
CREATE FUNCTION retention_moved() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    -- Somebody may be deleting everything in the other category.
    PERFORM FROM employees WHERE id = OLD.employee_id FOR KEY SHARE;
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
ALTER TABLE employees ADD COLUMN redacted_at timestamptz,
    DROP CONSTRAINT employees_last_name_check,
    ADD CONSTRAINT employees_last_name_check CHECK (last_name <> '' OR redacted_at IS NOT NULL);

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

-- Nothing in the log changes, and only what is old enough can be deleted, whoever asks.
DROP TRIGGER log_is_final ON log;
CREATE TRIGGER log_is_final BEFORE UPDATE OR TRUNCATE ON log FOR EACH STATEMENT EXECUTE FUNCTION log_is_final();
CREATE FUNCTION log_stays() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT log_may_go(OLD.at, OLD.user_id, OLD.employees, OLD.account) THEN
        RAISE EXCEPTION 'The log can''t be changed.';
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER log_stays BEFORE DELETE ON log FOR EACH ROW EXECUTE FUNCTION log_stays();

-- What was there before a change, of people on hold. It goes when no hold covers them anymore.
CREATE TABLE kept_versions (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    source      text NOT NULL, -- the table
    was         jsonb NOT NULL,
    removed     boolean NOT NULL,
    user_id     uuid REFERENCES users ON DELETE SET NULL,
    at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX kept_versions_employee ON kept_versions (employee_id, id);

-- Set while an administrator deletes somebody: then the log gets one entry, and nothing is kept.
CREATE FUNCTION erasing() RETURNS boolean LANGUAGE sql STABLE AS $$ SELECT coalesce(current_setting('serenehr.erasing', true), '') <> '' $$;

-- TG_ARGV[0] is the SQL for whose row old is.
CREATE FUNCTION keep_version() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    was      jsonb := to_jsonb(OLD);
    quiet    text[] := '{changed_at,updated_at,changed_by,made_at,version,last_save,paid,done,earlier}';
    employee bigint;
BEGIN
    IF erasing() OR TG_OP = 'UPDATE' AND was - quiet = to_jsonb(NEW) - quiet THEN
        RETURN NULL;
    END IF;
    employee := CASE TG_TABLE_NAME
        WHEN 'employees' THEN (was ->> 'id')::bigint
        WHEN 'approval_decisions' THEN (SELECT a.employee_id FROM approvals a WHERE a.id = (was ->> 'approval_id')::bigint)
        WHEN 'time_off_request_days' THEN (SELECT q.employee_id FROM time_off_requests q WHERE q.id = (was ->> 'request_id')::bigint)
        ELSE (was ->> 'employee_id')::bigint END;
    -- A hold doesn't end before this is saved: then it takes this version with it. Whoever changes
    -- a hold locks its people first, so that comes first here too.
    IF employee IS NULL OR NOT on_hold(employee) THEN
        RETURN NULL;
    END IF;
    PERFORM FROM employees e WHERE e.id = employee FOR KEY SHARE;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM FROM holds h WHERE h.ended_at IS NULL AND (h.everybody OR EXISTS (SELECT FROM hold_people p WHERE p.hold_id = h.id AND p.employee_id = employee)) FOR SHARE;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF TG_TABLE_NAME = 'review_papers' THEN
        was := was || jsonb_build_object('answers', (SELECT coalesce(jsonb_agg(jsonb_build_object('question', q.text, 'text', a.text, 'level', a.level) ORDER BY q.position), '[]')
            FROM review_answers a JOIN review_questions q ON q.id = a.question_id WHERE a.paper_id = (was ->> 'id')::bigint));
    END IF;
    INSERT INTO kept_versions (employee_id, source, was, removed, user_id)
    VALUES (employee, TG_TABLE_NAME, was, TG_OP = 'DELETE', (SELECT u.id FROM users u WHERE u.id = log_user()));
    RETURN NULL;
END $$;
DO $$
DECLARE
    name text;
BEGIN
    FOREACH name IN ARRAY '{employees,goals,goal_milestones,goal_shares,goal_comments,custom_field_values,custom_table_rows,time_off_requests,time_off_request_days,time_off_assignments,approvals,approval_decisions,change_requests,pay_rows,job_rows,week_rows,status_rows,stand_ins,employee_files}'::text[] LOOP
        EXECUTE format('CREATE TRIGGER keep_version AFTER UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION keep_version()', name);
    END LOOP;
END $$;
CREATE TRIGGER keep_version AFTER UPDATE OR DELETE ON photos FOR EACH ROW WHEN (OLD.size = 'original') EXECUTE FUNCTION keep_version();
-- What a policy does by itself can be worked out again.
CREATE TRIGGER keep_version AFTER UPDATE OR DELETE ON time_off_entries FOR EACH ROW WHEN (OLD.kind NOT IN ('accrued', 'expired', 'reset')) EXECUTE FUNCTION keep_version();
-- Drafts aren't kept. What was final is, with its answers, before its writer goes on with it.
CREATE TRIGGER keep_version AFTER UPDATE OR DELETE ON review_papers FOR EACH ROW WHEN (OLD.done_at IS NOT NULL) EXECUTE FUNCTION keep_version();

-- The server answers 409 to this, with the detail as the reason.
CREATE FUNCTION refuse(reason text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'This can''t be done with this record: %.', reason USING ERRCODE = 'SR409', DETAIL = reason;
END $$;
CREATE FUNCTION held_stays() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF on_hold(CASE TG_TABLE_NAME WHEN 'employees' THEN (to_jsonb(OLD) ->> 'id')::bigint ELSE (to_jsonb(OLD) ->> 'employee_id')::bigint END) THEN
        PERFORM refuse('stays'); -- only administrators may know about holds
    END IF;
    RETURN OLD;
END $$;
CREATE TRIGGER held_stays BEFORE DELETE ON employee_files FOR EACH ROW EXECUTE FUNCTION held_stays();
CREATE TRIGGER held_stays BEFORE DELETE ON employees FOR EACH ROW EXECUTE FUNCTION held_stays();

-- Nobody changes or adds anything about somebody whose name was scrubbed. What a policy did and
-- the time of the last change don't count.
CREATE FUNCTION redacted_stays() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    quiet text[] := '{changed_at,paid,done}';
    row   jsonb := to_jsonb(CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END);
BEGIN
    IF NOT erasing() AND (TG_OP <> 'UPDATE' OR to_jsonb(OLD) - quiet <> row - quiet)
        AND EXISTS (SELECT FROM employees e WHERE e.redacted_at IS NOT NULL
            AND e.id = (row ->> CASE TG_TABLE_NAME WHEN 'employees' THEN 'id' ELSE 'employee_id' END)::bigint) THEN
        PERFORM refuse('redacted');
    END IF;
    RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
END $$;
CREATE TRIGGER redacted_stays BEFORE UPDATE OR DELETE ON employees FOR EACH ROW WHEN (OLD.redacted_at IS NOT NULL) EXECUTE FUNCTION redacted_stays();
DO $$
DECLARE
    name text;
BEGIN
    FOREACH name IN ARRAY '{photos,goals,goal_milestones,goal_shares,goal_comments,review_people,review_papers,custom_field_values,custom_table_rows,time_off_requests,time_off_assignments,approvals,change_requests,pay_rows,job_rows,week_rows,status_rows,stand_ins,employee_files,imported_ids,job_teams,hold_people,history_changes}'::text[] LOOP
        EXECUTE format('CREATE TRIGGER redacted_stays BEFORE INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION redacted_stays()', name);
    END LOOP;
END $$;
CREATE TRIGGER redacted_stays BEFORE INSERT ON time_off_entries FOR EACH ROW
    WHEN (NEW.kind NOT IN ('accrued', 'expired', 'reset') OR NEW.hours IS NOT NULL) EXECUTE FUNCTION redacted_stays();

-- Somebody asked for a copy of their records, for deletion, or both.
CREATE TABLE record_requests (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    copy        boolean NOT NULL,
    deletion    boolean NOT NULL,
    asked_on    date NOT NULL,
    extended_to date,
    extension   text NOT NULL DEFAULT '',
    closed_at   timestamptz,
    created_by  uuid REFERENCES users ON DELETE SET NULL,
    -- Whether the administrators were told a week before the answer is due, and on the day.
    told_week   boolean NOT NULL DEFAULT false,
    told_day    boolean NOT NULL DEFAULT false,
    CHECK (copy OR deletion)
);
ALTER TABLE history_changes ADD COLUMN people jsonb;
CREATE INDEX record_requests_employee ON record_requests (employee_id);
CREATE TRIGGER redacted_stays BEFORE INSERT OR UPDATE OR DELETE ON record_requests FOR EACH ROW EXECUTE FUNCTION redacted_stays();

-- What was deleted, without a name. It has no references, because it outlives the person, and it
-- is kept without a limit: an import asks it whom to leave out.
CREATE TABLE erased (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL,
    kinds       text[] NOT NULL,
    whole       boolean NOT NULL,
    action      text NOT NULL CHECK (action IN ('delete', 'redact')),
    at          timestamptz NOT NULL DEFAULT now(),
    by          uuid,
    reason      text NOT NULL DEFAULT '',
    -- An administrator lets an import bring it again.
    allowed_at  timestamptz,
    allowed_by  uuid
);
CREATE INDEX erased_employee ON erased (employee_id);
-- BambooHR's number of the person.
CREATE TABLE erased_sources (
    erased_id bigint NOT NULL REFERENCES erased ON DELETE CASCADE,
    site      text NOT NULL,
    source    text NOT NULL,
    PRIMARY KEY (erased_id, site, source)
);
CREATE INDEX erased_sources_source ON erased_sources (site, source);
-- With which deletion a file went, so that it comes again when that is allowed.
ALTER TABLE imported_files ADD COLUMN erased_id bigint REFERENCES erased;

-- One entry says what an administrator deleted, instead of one for every row.
CREATE FUNCTION log_erasing() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RETURN CASE WHEN erasing() AND NEW.subject <> 'records' THEN NULL ELSE NEW END;
END $$;
CREATE TRIGGER log_erasing BEFORE INSERT ON log FOR EACH ROW EXECUTE FUNCTION log_erasing();

-- The manager was deleted. Then manager_id is empty, and the row says [Redacted].
ALTER TABLE job_rows ADD COLUMN manager_gone boolean NOT NULL DEFAULT false,
    ADD CHECK (NOT manager_gone OR manager_id IS NULL);

-- Whom a message is about, so that it goes with them.
ALTER TABLE notifications ADD COLUMN about_id bigint REFERENCES employees ON DELETE CASCADE;
CREATE INDEX notifications_about ON notifications (about_id) WHERE about_id IS NOT NULL;
CREATE FUNCTION message_about() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.about_id IS NULL AND TG_TABLE_NAME = 'notifications' THEN
        NEW.about_id := (SELECT d.about_id FROM notification_deliveries d WHERE d.id = (to_jsonb(NEW) ->> 'delivery_id')::bigint);
    END IF;
    NEW.about_id := coalesce(NEW.about_id, (SELECT a.employee_id FROM approvals a WHERE a.id = NEW.approval_id),
        (SELECT e.id FROM employees e WHERE e.id = coalesce(substring(NEW.link FROM '[?&]employee=(\d{1,18})'), substring(NEW.link FROM '^/reviews/\d+/(\d{1,18})'))::bigint));
    RETURN NEW;
END $$;
CREATE TRIGGER message_about BEFORE INSERT OR UPDATE OF link, approval_id ON notification_deliveries FOR EACH ROW EXECUTE FUNCTION message_about();
CREATE TRIGGER message_about BEFORE INSERT OR UPDATE OF link, approval_id ON notifications FOR EACH ROW EXECUTE FUNCTION message_about();
UPDATE notification_deliveries SET link = link;
UPDATE notifications SET link = link;

-- Messages to administrators. None says whom it is about.
ALTER TABLE notification_deliveries
    DROP CONSTRAINT notification_deliveries_kind_check,
    ADD CONSTRAINT notification_deliveries_kind_check CHECK (kind IN (
        'approvalWaiting', 'approvalReminder', 'requestApproved', 'requestRefused', 'deadline',
        'reviewToWrite', 'reviewDue', 'reviewOpen', 'reviewsLate', 'recordsDue', 'recordsRequestDue'));
ALTER TABLE notifications
    DROP CONSTRAINT notifications_kind_check,
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN (
        'approvalWaiting', 'approvalReminder', 'requestApproved', 'requestRefused', 'deadline',
        'reviewToWrite', 'reviewDue', 'reviewOpen', 'reviewsLate', 'recordsDue', 'recordsRequestDue'));
