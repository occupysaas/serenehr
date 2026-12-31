-- What was imported from a BambooHR account, by the ids that it has there. A second import finds
-- it by them, whatever got another name or number.
CREATE TABLE imported_ids (
    site        text NOT NULL,
    kind        text NOT NULL CHECK (kind IN ('person', 'row', 'field', 'table', 'column', 'choice')),
    -- BambooHR's: 12, jobInfo/77, 4340, customCerts, customCerts/4341, 4340/9
    source      text NOT NULL,
    -- Our id, or the name of a field, table or column. For a row it is as in jobInfo/12, with our table.
    ours        text NOT NULL,
    employee_id bigint REFERENCES employees ON DELETE CASCADE,
    PRIMARY KEY (site, kind, source),
    CHECK ((employee_id IS NOT NULL) = (kind IN ('person', 'row')))
);
CREATE INDEX imported_ids_employee ON imported_ids (employee_id);

ALTER TABLE imports ADD source text NOT NULL DEFAULT 'file' CHECK (source IN ('file', 'bamboohr'));
