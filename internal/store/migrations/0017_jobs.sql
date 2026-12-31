-- Jobs that the company looks for people for.
CREATE TABLE job_openings (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title           text NOT NULL CHECK (title <> ''),
    -- What someone chose. An open one that nobody looks after counts as on hold: see internal/jobs.
    status          text NOT NULL DEFAULT 'Draft' CHECK (status IN ('Draft', 'Open', 'On Hold', 'Filled', 'Canceled')),
    department_id   bigint REFERENCES list_options,
    -- 0 is on-site, 1 remote and 2 hybrid, as in BambooHR's API.
    place           integer NOT NULL CHECK (place IN (0, 1, 2)),
    location_id     bigint REFERENCES list_options CHECK ((location_id IS NULL) = (place = 1)),
    employment_type text NOT NULL CHECK (employment_type <> ''),
    experience      text NOT NULL DEFAULT '',
    compensation    text NOT NULL DEFAULT '',
    description     text NOT NULL DEFAULT '',
    -- Never on the public page.
    internal_code   text NOT NULL DEFAULT '',
    -- Which questions applicants get, as a program sent them. H2 asks them.
    questions       jsonb,
    lead_id         bigint REFERENCES employees ON DELETE SET NULL,
    posted_at       timestamptz,
    -- The company's day on which someone last looked after it.
    active_on       date NOT NULL,
    -- Openings aren't erased, because employers must keep hiring records for a time.
    deleted_at      timestamptz,
    created_by      uuid REFERENCES users ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    changed_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX job_openings_lead ON job_openings (lead_id);

-- Who sees an opening besides its lead.
CREATE TABLE job_teams (
    opening_id  bigint NOT NULL REFERENCES job_openings ON DELETE CASCADE,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    PRIMARY KEY (opening_id, employee_id)
);
CREATE INDEX job_teams_employee ON job_teams (employee_id);

ALTER TABLE company_settings
    ADD COLUMN careers boolean NOT NULL DEFAULT false,
    ADD COLUMN company_name text NOT NULL DEFAULT '',
    -- Where people send applications.
    ADD COLUMN careers_email text NOT NULL DEFAULT '',
    ADD CHECK (NOT careers OR company_name <> '');

CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON job_openings FOR EACH ROW EXECUTE FUNCTION log_change('', 'title', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON job_teams FOR EACH ROW WHEN (pg_trigger_depth() = 0) EXECUTE FUNCTION log_change('employee_id', '', '');

UPDATE roles SET permissions = permissions || '{jobs.manage}' WHERE 'lists.manage' = ANY (permissions);
