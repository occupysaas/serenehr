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
