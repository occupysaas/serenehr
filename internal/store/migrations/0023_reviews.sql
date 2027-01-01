-- Rounds in which everyone is reviewed. Who writes what isn't stored while a round runs: package
-- reviews works it out from the job history, what people chose and what was begun.
CREATE TABLE review_rounds (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name         text NOT NULL CHECK (name <> ''),
    -- The time that is looked at.
    starts       date NOT NULL,
    ends         date NOT NULL CHECK (ends >= starts),
    -- Notes of earlier managers are due with the self-reviews.
    self_due     date NOT NULL,
    manager_due  date NOT NULL CHECK (manager_due >= self_due),
    -- Without started_at it is a draft.
    started_at   timestamptz,
    ended_at     timestamptz CHECK (ended_at IS NULL OR started_at IS NOT NULL),
    -- Whom it is for: {"departments": [], "divisions": [], "locations": []} with ids of
    -- list_options, and everyone without any. hired_by leaves out who came later.
    places       jsonb NOT NULL DEFAULT '{}',
    hired_by     date,
    -- Whether the manager gives one rating for everything.
    overall      boolean NOT NULL DEFAULT true,
    -- From lowest to highest: [{"name": "", "explanation": ""}].
    scale        jsonb NOT NULL,
    -- Goes up with each change, so that nobody overwrites what someone else changed since.
    version      integer NOT NULL DEFAULT 1,
    -- Goes up when the questions change, for the log.
    form_version integer NOT NULL DEFAULT 1,
    created_by   uuid REFERENCES users ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    changed_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE review_questions (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    round_id    bigint NOT NULL REFERENCES review_rounds ON DELETE CASCADE,
    position    integer NOT NULL,
    text        text NOT NULL CHECK (text <> ''),
    explanation text NOT NULL DEFAULT '',
    required    boolean NOT NULL,
    asks        text NOT NULL CHECK (asks IN ('self', 'manager', 'both')),
    kind        text NOT NULL CHECK (kind IN ('text', 'scale')),
    UNIQUE (round_id, position)
);

-- What was decided about one person in a round.
CREATE TABLE review_people (
    round_id     bigint NOT NULL REFERENCES review_rounds ON DELETE CASCADE,
    employee_id  bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    -- Whether somebody added or took out this person. NULL leaves it to places and hired_by.
    single       boolean,
    -- Whether the person is in the round since it was started. NULL in a draft.
    taken        boolean,
    self         boolean NOT NULL DEFAULT true,
    manager      boolean NOT NULL DEFAULT true,
    -- Somebody chose writer_id. Without one the writer was deleted, and somebody has to choose again.
    chosen       boolean NOT NULL DEFAULT false,
    writer_id    bigint REFERENCES employees ON DELETE SET NULL CHECK (writer_id <> employee_id AND (chosen OR writer_id IS NULL)),
    -- The manager who doesn't get a begun review, because somebody decided so.
    kept_for_id  bigint REFERENCES employees ON DELETE SET NULL,
    added_on     date,
    -- The day on which the person was left out, so that nobody is asked about them again.
    asked_on     date,
    -- The day on which the person left and after which they go on.
    returned_for date,
    PRIMARY KEY (round_id, employee_id)
);
CREATE INDEX review_people_employee ON review_people (employee_id);
CREATE INDEX review_people_writer ON review_people (writer_id);

-- What somebody began to write. The text comes with it in a later migration.
CREATE TABLE review_papers (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    round_id     bigint NOT NULL REFERENCES review_rounds ON DELETE CASCADE,
    employee_id  bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('self', 'manager', 'note')),
    writer_id    bigint REFERENCES employees ON DELETE SET NULL,
    begun_at     timestamptz NOT NULL DEFAULT now(),
    done_at      timestamptz,
    -- Somebody else got the review. What was written stays, for its writer alone.
    set_aside_at timestamptz CHECK (set_aside_at IS NULL OR kind = 'manager'),
    UNIQUE (round_id, employee_id, kind, writer_id)
);
CREATE UNIQUE INDEX review_papers_one ON review_papers (round_id, employee_id, kind) WHERE kind <> 'note' AND set_aside_at IS NULL;
CREATE INDEX review_papers_employee ON review_papers (employee_id);
CREATE INDEX review_papers_writer ON review_papers (writer_id);

-- Who was in a round and who wrote what when it ended.
CREATE TABLE review_ended_people (
    round_id    bigint NOT NULL REFERENCES review_rounds ON DELETE CASCADE,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    stopped     boolean NOT NULL,
    PRIMARY KEY (round_id, employee_id)
);
CREATE INDEX review_ended_people_employee ON review_ended_people (employee_id);
CREATE TABLE review_ended (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    round_id    bigint NOT NULL REFERENCES review_rounds ON DELETE CASCADE,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('self', 'manager', 'note')),
    writer_id   bigint REFERENCES employees ON DELETE SET NULL,
    begun       boolean NOT NULL,
    done        boolean NOT NULL
);
CREATE INDEX review_ended_round ON review_ended (round_id, employee_id);
CREATE INDEX review_ended_employee ON review_ended (employee_id);
CREATE INDEX review_ended_writer ON review_ended (writer_id);

-- The log says what changed by the names that the interface has, and never a question or level.
CREATE FUNCTION log_review_round() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    changed text[] := '{}';
BEGIN
    IF TG_OP = 'UPDATE' THEN
        changed := array_remove(ARRAY[
            CASE WHEN OLD.name <> NEW.name THEN 'name' END,
            CASE WHEN (OLD.starts, OLD.ends) <> (NEW.starts, NEW.ends) THEN 'reviewPeriod' END,
            CASE WHEN OLD.self_due <> NEW.self_due THEN 'selfReviewsDue' END,
            CASE WHEN OLD.manager_due <> NEW.manager_due THEN 'managerReviewsDue' END,
            CASE WHEN OLD.places <> NEW.places OR OLD.hired_by IS DISTINCT FROM NEW.hired_by THEN 'reviewPeople' END,
            CASE WHEN OLD.form_version <> NEW.form_version THEN 'questions' END,
            CASE WHEN OLD.scale <> NEW.scale THEN 'ratingScale' END,
            CASE WHEN OLD.overall <> NEW.overall THEN 'overallRating' END,
            CASE WHEN OLD.started_at IS NULL AND NEW.started_at IS NOT NULL THEN 'started' END,
            CASE WHEN OLD.started_at IS NOT NULL AND NEW.started_at IS NULL THEN 'withdrawn' END,
            CASE WHEN OLD.ended_at IS NULL AND NEW.ended_at IS NOT NULL THEN 'ended' END,
            CASE WHEN OLD.ended_at IS NOT NULL AND NEW.ended_at IS NULL THEN 'opened' END], NULL);
        IF changed = '{}' THEN
            RETURN NULL;
        END IF;
    END IF;
    INSERT INTO log (user_id, action, subject, employees, label, fields) VALUES (
        log_user(), CASE TG_OP WHEN 'INSERT' THEN 'add' WHEN 'UPDATE' THEN 'change' ELSE 'remove' END, TG_TABLE_NAME, '{}',
        CASE WHEN TG_OP = 'DELETE' THEN OLD.name ELSE NEW.name END, changed);
    RETURN NULL;
END $$;
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON review_rounds FOR EACH ROW EXECUTE FUNCTION log_review_round();

-- Who writes the review after a decision that doesn't say it: today's manager, or who keeps it.
CREATE FUNCTION log_review_writer() RETURNS bigint LANGUAGE sql STABLE AS $$
    SELECT nullif(current_setting('serenehr.review_writer', true), '')::bigint
$$;

-- Only what somebody decided. Starting a round has one entry, and not one for each person.
CREATE FUNCTION log_review_person() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    was     review_people;
    changed text[];
BEGIN
    IF TG_OP = 'UPDATE' THEN
        was := OLD;
    ELSE
        was.self := true;
        was.manager := true;
        was.chosen := false;
    END IF;
    changed := array_remove(ARRAY[
        CASE WHEN NEW.single IS DISTINCT FROM was.single OR NEW.asked_on <> was.asked_on THEN CASE WHEN NEW.single THEN 'added' ELSE 'takenOut' END END,
        CASE WHEN NEW.returned_for <> coalesce(was.returned_for, '-infinity') THEN 'goesOn' END,
        CASE WHEN NEW.self <> was.self THEN 'selfReview' END,
        CASE WHEN NEW.manager <> was.manager THEN 'managerReview' END,
        CASE WHEN NEW.chosen <> was.chosen OR NEW.writer_id IS DISTINCT FROM was.writer_id THEN 'writer' END,
        CASE WHEN NEW.kept_for_id <> coalesce(was.kept_for_id, 0) THEN 'keptWriter' END], NULL);
    IF changed <> '{}' THEN
        INSERT INTO log (user_id, action, subject, employees, label, fields)
        SELECT log_user(), 'change', TG_TABLE_NAME, array_remove(ARRAY[NEW.employee_id, CASE WHEN changed && '{writer,keptWriter}' THEN coalesce(NEW.writer_id, log_review_writer()) END], NULL), r.name, changed
        FROM review_rounds r WHERE r.id = NEW.round_id;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER log_change AFTER INSERT OR UPDATE ON review_people FOR EACH ROW WHEN (pg_trigger_depth() = 0) EXECUTE FUNCTION log_review_person();

-- A begun review that somebody else got, or that came back to its writer.
CREATE FUNCTION log_review_paper() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO log (user_id, action, subject, employees, label, fields)
    SELECT log_user(), 'change', TG_TABLE_NAME, array_remove(ARRAY[NEW.employee_id, NEW.writer_id, CASE WHEN NEW.set_aside_at IS NOT NULL THEN log_review_writer() END], NULL), r.name,
        ARRAY[CASE WHEN NEW.set_aside_at IS NULL THEN 'broughtBack' ELSE 'setAside' END]
    FROM review_rounds r WHERE r.id = NEW.round_id;
    RETURN NULL;
END $$;
CREATE TRIGGER log_change AFTER UPDATE ON review_papers FOR EACH ROW WHEN ((OLD.set_aside_at IS NULL) <> (NEW.set_aside_at IS NULL)) EXECUTE FUNCTION log_review_paper();

-- Whoever may change everything about everyone runs the rounds.
UPDATE roles r SET permissions = permissions || '{reviews.manage}'
WHERE EXISTS (SELECT FROM role_access a WHERE a.role_id = r.id AND a.scope = 'everyone' AND a.field = '*' AND a.level = 'edit');
