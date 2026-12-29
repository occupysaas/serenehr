-- How far a balance may go below zero, in the units of the type.
ALTER TABLE time_off_policies ADD COLUMN below numeric(9, 4) NOT NULL DEFAULT 0 CHECK (below >= 0);

CREATE TABLE time_off_requests (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    type_id     bigint NOT NULL REFERENCES time_off_types,
    -- Empty for what was recorded directly.
    approval_id bigint UNIQUE REFERENCES approvals ON DELETE CASCADE,
    replaces    bigint REFERENCES time_off_requests ON DELETE SET NULL,
    -- The words of BambooHR's API.
    state       text NOT NULL CHECK (state IN ('requested', 'approved', 'denied', 'canceled', 'superceded')),
    starts      date NOT NULL,
    ends        date NOT NULL CHECK (ends >= starts),
    note        text NOT NULL DEFAULT '',
    answer      text NOT NULL DEFAULT '',
    created_by  uuid REFERENCES users ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    changed_by  uuid REFERENCES users ON DELETE SET NULL,
    changed_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX time_off_requests_employee ON time_off_requests (employee_id, starts);
CREATE INDEX time_off_requests_changed ON time_off_requests (changed_at);
-- Only one can wait to take the place of another.
CREATE UNIQUE INDEX time_off_requests_replaces ON time_off_requests (replaces) WHERE state = 'requested';

-- What each day costs, in the units of the type. Never changed.
CREATE TABLE time_off_request_days (
    request_id bigint NOT NULL REFERENCES time_off_requests ON DELETE CASCADE,
    day        date NOT NULL,
    amount     numeric(9, 4) NOT NULL CHECK (amount > 0),
    PRIMARY KEY (request_id, day)
);

-- The request that an entry is for.
ALTER TABLE time_off_entries ADD COLUMN request_id bigint REFERENCES time_off_requests ON DELETE SET NULL;
CREATE INDEX time_off_entries_request ON time_off_entries (request_id);

CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON time_off_requests FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
