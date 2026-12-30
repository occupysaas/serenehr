-- accruing has a balance that grows by itself, as its schedule says.
ALTER TABLE time_off_policies DROP CONSTRAINT time_off_policies_kind_check,
    ADD CONSTRAINT time_off_policies_kind_check CHECK (kind IN ('manual', 'discretionary', 'accruing')),
    -- When the schedule last changed, so that the log tells it.
    ADD COLUMN schedule_changed timestamptz;

-- The schedules that a policy has after each other.
CREATE TABLE time_off_schedules (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    policy_id  bigint NOT NULL REFERENCES time_off_policies ON DELETE CASCADE,
    -- The first day that it counts. Empty for the first one, which counts from the beginning.
    starts     date,
    -- As in the interface's API. Go checks it, and nothing in SQL reads its parts.
    schedule   jsonb NOT NULL,
    created_by uuid REFERENCES users ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE NULLS NOT DISTINCT (policy_id, starts)
);

-- Only for accruing policies: the first day that the policy counts for the person, the last
-- day that they earned something for, and the last day that is written.
ALTER TABLE time_off_assignments ADD COLUMN starts date, ADD COLUMN paid date, ADD COLUMN done date;
CREATE INDEX time_off_assignments_done ON time_off_assignments (done) WHERE starts IS NOT NULL;

-- The last day on which each balance was cut, with what counted then, so that something that
-- comes late can correct it after the policy changed or ended.
CREATE TABLE time_off_cuts (
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    type_id     bigint NOT NULL REFERENCES time_off_types ON DELETE CASCADE,
    day         date NOT NULL,
    -- Empty if everything carried over.
    carry       numeric(9, 4),
    reset       boolean NOT NULL,
    PRIMARY KEY (employee_id, type_id)
);

ALTER TABLE time_off_entries DROP CONSTRAINT time_off_entries_kind_check,
    -- accrued was earned, expired didn't carry over, and reset lifts a balance below zero to zero.
    ADD CONSTRAINT time_off_entries_kind_check CHECK (kind IN ('adjustment', 'used', 'accrued', 'expired', 'reset')),
    -- The days that it was earned for.
    ADD COLUMN from_day date,
    ADD COLUMN to_day   date,
    -- The hours of work that it was earned with.
    ADD COLUMN hours    numeric(9, 4) CHECK (hours > 0);
-- Hours can't be entered twice.
CREATE UNIQUE INDEX time_off_entries_hours_key ON time_off_entries (employee_id, type_id, day) WHERE hours IS NOT NULL;

-- What a policy does by itself isn't a change by anyone, and the entries tell it already.
DROP TRIGGER log_change ON time_off_entries;
CREATE TRIGGER log_change AFTER INSERT ON time_off_entries FOR EACH ROW WHEN (NEW.kind IN ('adjustment', 'used') OR NEW.hours IS NOT NULL)
    EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_changed AFTER UPDATE OR DELETE ON time_off_entries FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
DROP TRIGGER log_change ON time_off_assignments;
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OF policy_id, starts OR DELETE ON time_off_assignments FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
