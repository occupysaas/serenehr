-- People who work or worked at the company. An employee can have an account to sign in
-- with, but doesn't need one, and an account doesn't need an employee.
CREATE TABLE employees (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id         uuid UNIQUE REFERENCES users ON DELETE SET NULL,
    status          text NOT NULL DEFAULT 'Active' CHECK (status IN ('Active', 'Inactive')),
    employee_number text UNIQUE,
    first_name      text NOT NULL CHECK (first_name <> ''),
    middle_name     text,
    last_name       text NOT NULL CHECK (last_name <> ''),
    preferred_name  text,
    pronouns        text,
    birth_date      date,
    gender          text,
    marital_status  text,
    work_email      text,
    home_email      text,
    work_phone      text,
    work_extension  text,
    mobile_phone    text,
    home_phone      text,
    linkedin_url    text,
    address1        text,
    address2        text,
    city            text,
    state           text,
    zipcode         text,
    country         text,
    hire_date       date,
    original_hire_date date,
    created_at      timestamptz NOT NULL DEFAULT now(),
    -- The last change to anything that belongs to the employee.
    changed_at      timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX employees_work_email_key ON employees (lower(work_email));
CREATE INDEX employees_changed_at ON employees (changed_at);
