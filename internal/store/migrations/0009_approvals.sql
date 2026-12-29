-- Who has to approve each kind of request. steps is a list of steps in order, each with
-- approvers, of whom one or all are needed: see internal/approvals.
CREATE TABLE approval_rules (
    kind  text PRIMARY KEY,
    steps jsonb NOT NULL
);
INSERT INTO approval_rules VALUES ('timeOff', '[{"all": false, "approvers": [{"kind": "manager", "id": ""}]}]');

-- Requests on their way. What is asked for is in the table of its kind.
CREATE TABLE approvals (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind        text NOT NULL,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    asked_by    uuid REFERENCES users ON DELETE SET NULL,
    -- The rule as it was when the request was made.
    steps       jsonb NOT NULL,
    step        integer NOT NULL DEFAULT 0,
    state       text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'approved', 'refused', 'cancelled')),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX approvals_pending ON approvals (kind, id) WHERE state = 'pending';
CREATE INDEX approvals_employee ON approvals (employee_id);

CREATE TABLE approval_decisions (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    approval_id bigint NOT NULL REFERENCES approvals ON DELETE CASCADE,
    step        integer NOT NULL,
    -- Which approvers of the step this is the answer of, from 0.
    slots       integer[] NOT NULL,
    user_id     uuid REFERENCES users ON DELETE SET NULL,
    approved    boolean NOT NULL,
    note        text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX approval_decisions_approval ON approval_decisions (approval_id);

-- Who decides while someone is away, from the first to the last day.
CREATE TABLE stand_ins (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    stand_in_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    starts      date NOT NULL,
    ends        date NOT NULL,
    CHECK (starts <= ends),
    CHECK (employee_id <> stand_in_id)
);
CREATE INDEX stand_ins_employee ON stand_ins (employee_id, ends);
CREATE INDEX stand_ins_stand_in ON stand_ins (stand_in_id, ends);

CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON approval_rules FOR EACH ROW EXECUTE FUNCTION log_change('', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON approvals FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON stand_ins FOR EACH ROW EXECUTE FUNCTION log_change('employee_id', '', '');
