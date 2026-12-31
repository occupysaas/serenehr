-- What someone wants to reach. Milestones, people and comments also have its employee, so that
-- the log knows whom they are about.
CREATE TABLE goals (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id     bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    title           text NOT NULL CHECK (title <> ''),
    description     text NOT NULL DEFAULT '',
    due             date NOT NULL,
    -- With milestones, the server works it out from them.
    percent         integer NOT NULL DEFAULT 0 CHECK (percent BETWEEN 0 AND 100),
    completed_on    date CHECK ((completed_on IS NOT NULL) = (percent = 100)),
    with_milestones boolean NOT NULL DEFAULT false,
    closed_at       timestamptz,
    -- A goal of someone above that this one helps with.
    aligns_with     bigint REFERENCES goals ON DELETE SET NULL,
    created_by      uuid REFERENCES users ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    changed_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, employee_id)
);
CREATE INDEX goals_employee ON goals (employee_id, due, id);
CREATE INDEX goals_aligns_with ON goals (aligns_with);

CREATE TABLE goal_milestones (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    goal_id     bigint NOT NULL,
    employee_id bigint NOT NULL,
    title       text NOT NULL CHECK (title <> ''),
    done_at     timestamptz,
    changed_by  uuid REFERENCES users ON DELETE SET NULL,
    changed_at  timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (goal_id, employee_id) REFERENCES goals (id, employee_id) ON DELETE CASCADE
);
CREATE INDEX goal_milestones_goal ON goal_milestones (goal_id, id);

-- Whom a goal is shared with, besides its owner.
CREATE TABLE goal_shares (
    goal_id     bigint NOT NULL,
    employee_id bigint NOT NULL,
    shared_with bigint NOT NULL REFERENCES employees ON DELETE CASCADE CHECK (shared_with <> employee_id),
    PRIMARY KEY (goal_id, shared_with),
    FOREIGN KEY (goal_id, employee_id) REFERENCES goals (id, employee_id) ON DELETE CASCADE
);
CREATE INDEX goal_shares_with ON goal_shares (shared_with);

CREATE TABLE goal_comments (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    goal_id     bigint NOT NULL,
    employee_id bigint NOT NULL,
    author_id   uuid REFERENCES users ON DELETE SET NULL,
    text        text NOT NULL CHECK (text <> ''),
    created_at  timestamptz NOT NULL DEFAULT now(),
    changed_at  timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (goal_id, employee_id) REFERENCES goals (id, employee_id) ON DELETE CASCADE
);
CREATE INDEX goal_comments_goal ON goal_comments (goal_id, id);

-- Without the title, which can be private. What goes with a goal is told by the entry of the goal.
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON goals FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON goal_milestones FOR EACH ROW WHEN (pg_trigger_depth() = 0) EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON goal_shares FOR EACH ROW WHEN (pg_trigger_depth() = 0) EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON goal_comments FOR EACH ROW WHEN (pg_trigger_depth() = 0) EXECUTE FUNCTION log_change('employee_id', '', '');

INSERT INTO role_access (role_id, scope, field, level)
SELECT id, 'self', 'goals', 'edit' FROM roles WHERE kind = 'employees'
UNION ALL SELECT id, 'below', 'goals', 'edit' FROM roles WHERE kind = 'managers';
