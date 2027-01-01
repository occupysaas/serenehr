-- What people write in a round of reviews, and when both sides can read it.
ALTER TABLE review_papers
    -- Goes up with each change, so that an old page doesn't overwrite a newer text.
    ADD COLUMN version   integer NOT NULL DEFAULT 1,
    -- The id that the page gave its last save. The same one again isn't a change, because its
    -- answer may have got lost.
    ADD COLUMN last_save text NOT NULL DEFAULT '',
    ADD COLUMN note      text NOT NULL DEFAULT '' CHECK (note = '' OR kind = 'note'),
    -- A level of the scale, from 0 for the lowest.
    ADD COLUMN overall   integer CHECK (overall IS NULL OR kind = 'manager');

CREATE TABLE review_answers (
    paper_id    bigint NOT NULL REFERENCES review_papers ON DELETE CASCADE,
    question_id bigint NOT NULL REFERENCES review_questions ON DELETE CASCADE,
    text        text NOT NULL DEFAULT '',
    level       integer,
    CHECK (text <> '' OR level IS NOT NULL),
    PRIMARY KEY (paper_id, question_id)
);
CREATE INDEX review_answers_question ON review_answers (question_id);

ALTER TABLE review_people
    -- When what was final could be read by both sides. It is never taken back, and then nobody
    -- writes about this person in this round anymore.
    ADD COLUMN opened_at   timestamptz,
    -- Who reads it besides the person: the writer of the manager's review, or the manager of
    -- that day if there is none.
    ADD COLUMN opened_to   bigint REFERENCES employees ON DELETE SET NULL,
    -- Later dates for this person alone.
    ADD COLUMN self_due    date,
    ADD COLUMN manager_due date;
CREATE INDEX review_people_opened_to ON review_people (opened_to);

-- A begun review that somebody else got or that came back to its writer, and what somebody
-- finalized or took back. Never that somebody saved a draft.
CREATE OR REPLACE FUNCTION log_review_paper() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO log (user_id, action, subject, employees, label, fields)
    SELECT log_user(), 'change', TG_TABLE_NAME,
        array_remove(ARRAY[NEW.employee_id, nullif(NEW.writer_id, NEW.employee_id), CASE WHEN OLD.set_aside_at IS NULL AND NEW.set_aside_at IS NOT NULL THEN log_review_writer() END], NULL), r.name,
        array_remove(ARRAY[
            CASE WHEN OLD.set_aside_at IS NULL AND NEW.set_aside_at IS NOT NULL THEN 'setAside' WHEN OLD.set_aside_at IS NOT NULL AND NEW.set_aside_at IS NULL THEN 'broughtBack' END,
            CASE WHEN OLD.done_at IS NULL AND NEW.done_at IS NOT NULL THEN 'final' WHEN OLD.done_at IS NOT NULL AND NEW.done_at IS NULL THEN 'takenBack' END], NULL)
    FROM review_rounds r WHERE r.id = NEW.round_id;
    RETURN NULL;
END $$;
DROP TRIGGER log_change ON review_papers;
CREATE TRIGGER log_change AFTER UPDATE ON review_papers FOR EACH ROW
    WHEN ((OLD.set_aside_at IS NULL) <> (NEW.set_aside_at IS NULL) OR (OLD.done_at IS NULL) <> (NEW.done_at IS NULL)) EXECUTE FUNCTION log_review_paper();

-- As before, and that somebody got more time.
CREATE OR REPLACE FUNCTION log_review_person() RETURNS trigger LANGUAGE plpgsql AS $$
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
        CASE WHEN NEW.kept_for_id <> coalesce(was.kept_for_id, 0) THEN 'keptWriter' END,
        CASE WHEN NEW.self_due IS DISTINCT FROM was.self_due OR NEW.manager_due IS DISTINCT FROM was.manager_due THEN 'moreTime' END], NULL);
    IF changed <> '{}' THEN
        INSERT INTO log (user_id, action, subject, employees, label, fields)
        SELECT log_user(), 'change', TG_TABLE_NAME, array_remove(ARRAY[NEW.employee_id, CASE WHEN changed && '{writer,keptWriter}' THEN coalesce(NEW.writer_id, log_review_writer()) END], NULL), r.name, changed
        FROM review_rounds r WHERE r.id = NEW.round_id;
    END IF;
    RETURN NULL;
END $$;

-- Messages about reviews. about_id is whom a message is about, for its link.
ALTER TABLE notification_deliveries
    ADD COLUMN about_id bigint REFERENCES employees ON DELETE CASCADE,
    DROP CONSTRAINT notification_deliveries_kind_check,
    ADD CONSTRAINT notification_deliveries_kind_check CHECK (kind IN (
        'approvalWaiting', 'approvalReminder', 'requestApproved', 'requestRefused', 'deadline',
        'reviewToWrite', 'reviewDue', 'reviewOpen', 'reviewsLate'));
CREATE INDEX notification_deliveries_about ON notification_deliveries (about_id) WHERE about_id IS NOT NULL;
ALTER TABLE notifications
    DROP CONSTRAINT notifications_kind_check,
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN (
        'approvalWaiting', 'approvalReminder', 'requestApproved', 'requestRefused', 'deadline',
        'reviewToWrite', 'reviewDue', 'reviewOpen', 'reviewsLate'));

-- What somebody was told about a round, so that they aren't told twice, also by two servers.
CREATE TABLE review_told (
    round_id bigint NOT NULL REFERENCES review_rounds ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    what     text NOT NULL CHECK (what IN ('reviewToWrite', 'reviewDue', 'reviewsLate')),
    -- The date that a reminder is about, and how many days before it.
    due      date,
    days     integer NOT NULL DEFAULT 0,
    -- The date of the message that said this too, if it got none of its own.
    told_with date,
    UNIQUE NULLS NOT DISTINCT (round_id, user_id, what, due, days)
);
CREATE INDEX review_told_user ON review_told (user_id);
