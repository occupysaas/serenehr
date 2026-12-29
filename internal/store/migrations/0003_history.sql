-- The choices of lists that the company makes itself, such as job titles. An archived one
-- can't be chosen anymore, and stays where it was used.
CREATE TABLE list_options (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    list        text NOT NULL,
    name        text NOT NULL CHECK (name <> ''),
    -- For an employment status: whoever has it doesn't work here anymore.
    ends        boolean NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    archived    boolean NOT NULL DEFAULT false,
    archived_at timestamptz
);
CREATE UNIQUE INDEX list_options_name_key ON list_options (list, lower(name));
INSERT INTO list_options (list, name, ends) VALUES
    ('employmentHistoryStatus', 'Full-Time', false),
    ('employmentHistoryStatus', 'Part-Time', false),
    ('employmentHistoryStatus', 'Contractor', false),
    ('employmentHistoryStatus', 'Terminated', true);

-- What is true from a day on, until the next row of the same employee. Of two rows with the
-- same day, the later one counts.
CREATE TABLE job_rows (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id   bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    starts        date NOT NULL,
    job_title_id  bigint REFERENCES list_options,
    department_id bigint REFERENCES list_options,
    division_id   bigint REFERENCES list_options,
    location_id   bigint REFERENCES list_options,
    manager_id    bigint REFERENCES employees CHECK (manager_id <> employee_id)
);
CREATE INDEX job_rows_employee ON job_rows (employee_id, starts DESC, id DESC);
CREATE INDEX job_rows_manager ON job_rows (manager_id);

CREATE TABLE pay_rows (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    starts      date NOT NULL,
    rate        numeric NOT NULL CHECK (rate >= 0 AND rate < 1e12),
    currency    text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    type        text NOT NULL,
    paid_per    text NOT NULL,
    exempt      text,
    reason_id   bigint REFERENCES list_options,
    comment     text
);
CREATE INDEX pay_rows_employee ON pay_rows (employee_id, starts DESC, id DESC);

CREATE TABLE status_rows (
    id                 bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id        bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    starts             date NOT NULL,
    status_id          bigint NOT NULL REFERENCES list_options,
    termination_type   text,
    termination_reason_id bigint REFERENCES list_options,
    comment            text
);
CREATE INDEX status_rows_employee ON status_rows (employee_id, starts DESC, id DESC);

-- What a row said before it was corrected or removed. Nothing here is ever changed.
CREATE TABLE history_changes (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    table_name  text NOT NULL,
    row_id      bigint NOT NULL,
    removed     boolean NOT NULL,
    before      jsonb NOT NULL,
    user_id     uuid REFERENCES users ON DELETE SET NULL,
    changed_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX history_changes_employee ON history_changes (employee_id, id);

-- Whether someone works here now follows from their employment status.
INSERT INTO status_rows (employee_id, starts, status_id)
SELECT e.id, e.changed_at::date, o.id FROM employees e, list_options o
WHERE e.status = 'Inactive' AND o.list = 'employmentHistoryStatus' AND o.ends;
ALTER TABLE employees DROP COLUMN status;
