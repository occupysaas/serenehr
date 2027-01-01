-- Time off and files that come from a BambooHR account.

-- opening is what somebody had somewhere else on a day, or the difference to it. returned is time
-- that such a balance had taken already, and that came back when its request ended.
ALTER TABLE time_off_entries
    DROP CONSTRAINT time_off_entries_kind_check,
    ADD CONSTRAINT time_off_entries_kind_check CHECK (kind IN ('adjustment', 'used', 'accrued', 'expired', 'reset', 'opening', 'returned')),
    -- The difference of two amounts can have a digit more than they have.
    ALTER COLUMN amount TYPE numeric(10, 4);

DROP TRIGGER log_change ON time_off_entries;
CREATE TRIGGER log_change AFTER INSERT ON time_off_entries FOR EACH ROW WHEN (NEW.kind IN ('adjustment', 'used', 'opening', 'returned') OR NEW.hours IS NOT NULL)
    EXECUTE FUNCTION log_change('employee_id', '', '');

ALTER TABLE time_off_requests ADD COLUMN imported boolean NOT NULL DEFAULT false;
-- Whether an opening balance had taken the day already, so that no entry takes it.
-- It comes back when the request ends, unless there was no balance that could have taken it.
ALTER TABLE time_off_request_days
    ADD COLUMN covered boolean NOT NULL DEFAULT false,
    ADD COLUMN comes_back boolean NOT NULL DEFAULT false,
    ADD CHECK (covered OR NOT comes_back);

ALTER TABLE imported_ids
    DROP CONSTRAINT imported_ids_kind_check,
    ADD CONSTRAINT imported_ids_kind_check CHECK (kind IN ('person', 'row', 'field', 'table', 'column', 'choice', 'timeOffType', 'timeOffPolicy', 'request', 'holiday', 'fileCategory')),
    DROP CONSTRAINT imported_ids_check,
    ADD CONSTRAINT imported_ids_check CHECK ((employee_id IS NOT NULL) = (kind IN ('person', 'row', 'request')));

ALTER TABLE imports
    DROP CONSTRAINT imports_source_check,
    ADD CONSTRAINT imports_source_check CHECK (source IN ('file', 'bamboohr', 'timeOff', 'files'));

-- Files that were copied from a BambooHR account. A row stays when the file or the person is
-- deleted here, because the file may have been deleted for a reason and must not come back.
CREATE TABLE imported_files (
    site    text NOT NULL,
    source  text NOT NULL,
    -- As BambooHR's list had it, to see that a file changed there.
    size    bigint NOT NULL,
    file_id bigint REFERENCES employee_files ON DELETE SET NULL,
    PRIMARY KEY (site, source)
);
CREATE INDEX imported_files_file ON imported_files (file_id);
