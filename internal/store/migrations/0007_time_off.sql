-- What time off can be for, such as Vacation, and whether it is counted in hours or days.
CREATE TABLE time_off_types (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name     text NOT NULL CHECK (name <> ''),
    units    text NOT NULL CHECK (units IN ('hours', 'days')),
    archived boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX time_off_types_name_key ON time_off_types (lower(name));

-- manual has a balance that people enter, and discretionary has none: it isn't limited.
CREATE TABLE time_off_policies (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    type_id  bigint NOT NULL REFERENCES time_off_types,
    name     text NOT NULL CHECK (name <> ''),
    kind     text NOT NULL CHECK (kind IN ('manual', 'discretionary')),
    archived boolean NOT NULL DEFAULT false,
    UNIQUE (id, type_id)
);
CREATE UNIQUE INDEX time_off_policies_name_key ON time_off_policies (type_id, lower(name));

-- Everyone has at most one policy of each type.
CREATE TABLE time_off_assignments (
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    type_id     bigint NOT NULL,
    policy_id   bigint NOT NULL,
    PRIMARY KEY (employee_id, type_id),
    FOREIGN KEY (policy_id, type_id) REFERENCES time_off_policies (id, type_id)
);
CREATE INDEX time_off_assignments_policy ON time_off_assignments (policy_id);

-- A balance is the sum of these. They are never changed: another one corrects a mistake.
CREATE TABLE time_off_entries (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    type_id     bigint NOT NULL REFERENCES time_off_types,
    day         date NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('adjustment', 'used')),
    -- In the units of the type. Used time is below zero.
    amount      numeric(9, 4) NOT NULL,
    note        text NOT NULL DEFAULT '',
    created_by  uuid REFERENCES users ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX time_off_entries_employee ON time_off_entries (employee_id, type_id, day, id);

INSERT INTO role_access (role_id, scope, field, level)
SELECT id, 'self', 'timeOff', 'view' FROM roles WHERE kind = 'employees'
UNION ALL SELECT id, 'below', 'timeOff', 'view' FROM roles WHERE kind = 'managers';
UPDATE roles SET permissions = permissions || '{timeoff.manage}' WHERE 'lists.manage' = ANY (permissions);
