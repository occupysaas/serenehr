-- How long someone works on each weekday, from a day on: hours from Monday to Sunday, such
-- as 8,8,8,8,8,0,0. Without a row the company's week counts.
CREATE TABLE week_rows (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    starts      date NOT NULL,
    hours       text NOT NULL
);
CREATE INDEX week_rows_employee ON week_rows (employee_id, starts DESC, id DESC);

-- Settings that people change in the web app. There is one row.
CREATE TABLE company_settings (
    single    boolean PRIMARY KEY DEFAULT true CHECK (single),
    work_week text NOT NULL DEFAULT '8,8,8,8,8,0,0'
);
INSERT INTO company_settings DEFAULT VALUES;

CREATE TABLE holidays (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text NOT NULL CHECK (name <> ''),
    starts     date NOT NULL,
    ends       date CHECK (ends >= starts),
    -- Whether people see it who don't have it.
    public     boolean NOT NULL,
    countries  text[] NOT NULL,
    -- Who has it, and how it is paid, in the form of BambooHR's API.
    audience   jsonb NOT NULL,
    pay        jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz
);
CREATE INDEX holidays_starts ON holidays (starts) WHERE deleted_at IS NULL;

INSERT INTO role_access (role_id, scope, field, level)
SELECT id, 'self', 'workWeek', 'view' FROM roles WHERE kind = 'employees'
UNION ALL SELECT id, 'below', 'workWeek', 'view' FROM roles WHERE kind = 'managers';
UPDATE roles SET permissions = permissions || '{holidays.manage}' WHERE 'lists.manage' = ANY (permissions);
