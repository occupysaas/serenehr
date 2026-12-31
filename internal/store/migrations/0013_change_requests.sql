-- People can ask to change a field of their own record. It is between seeing and changing.
ALTER TABLE role_access DROP CONSTRAINT role_access_level_check;
ALTER TABLE role_access
    ADD CONSTRAINT role_access_level_check CHECK (level IN ('view', 'ask', 'edit')),
    ADD CONSTRAINT role_access_ask_self CHECK (level <> 'ask' OR scope = 'self');

-- What people may do with their own record at first. What a company changed stays as it is.
UPDATE role_access a SET level = CASE WHEN a.field = ANY ('{preferredName,pronouns,gender,mobilePhone,homePhone,homeEmail,linkedinUrl}') THEN 'edit' ELSE 'ask' END
FROM roles r
WHERE r.id = a.role_id AND r.kind = 'employees' AND a.scope = 'self' AND a.level = 'view'
    AND a.field = ANY ('{preferredName,pronouns,gender,mobilePhone,homePhone,homeEmail,linkedinUrl,firstName,middleName,lastName,address1,address2,city,state,zipcode,country,birthDate,marital}');

-- HR approves, because managers don't see addresses and birth dates. Without such a role it is
-- one that nobody has, so the administrators decide.
INSERT INTO approval_rules
SELECT 'details', jsonb_build_array(jsonb_build_object('all', false, 'approvers', jsonb_build_array(jsonb_build_object('kind', 'role', 'id', coalesce(
    (SELECT r.id::text FROM roles r JOIN role_access a ON a.role_id = r.id
     WHERE r.kind = 'custom' AND a.scope = 'everyone' AND a.field = '*' AND a.level = 'edit' ORDER BY r.name <> 'HR', r.id LIMIT 1), '0')))));

-- What someone asked for. How far it is stands in its approval, and the answers in
-- approval_decisions. A row never changes: whoever asks for more makes a new one.
CREATE TABLE change_requests (
    approval_id bigint PRIMARY KEY REFERENCES approvals ON DELETE CASCADE,
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    -- The values by the names of their fields. null empties one.
    fields      jsonb NOT NULL,
    note        text NOT NULL DEFAULT ''
);
CREATE INDEX change_requests_employee ON change_requests (employee_id, approval_id);

-- The log gets the names of the fields, and never what was asked for.
CREATE FUNCTION log_change_request() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    row change_requests := CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
BEGIN
    INSERT INTO log (user_id, action, subject, employees, fields) VALUES (
        log_user(), CASE TG_OP WHEN 'INSERT' THEN 'add' WHEN 'UPDATE' THEN 'change' ELSE 'remove' END, TG_TABLE_NAME, ARRAY[row.employee_id],
        CASE WHEN TG_OP = 'DELETE' THEN '{}' ELSE ARRAY(SELECT key FROM jsonb_object_keys(row.fields) key ORDER BY key) END);
    RETURN NULL;
END $$;
CREATE TRIGGER log_change AFTER INSERT OR UPDATE OR DELETE ON change_requests FOR EACH ROW EXECUTE FUNCTION log_change_request();
