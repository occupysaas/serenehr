-- Who may see and change what. Administrators (users.administrator) may do everything and
-- aren't here.
CREATE TABLE roles (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- 'employees' is for everyone who works here and 'managers' for everyone who has someone
    -- reporting to them, without being chosen. 'custom' is for those in role_members.
    kind        text NOT NULL DEFAULT 'custom' CHECK (kind IN ('employees', 'managers', 'custom')),
    name        text NOT NULL CHECK (name <> ''),
    permissions text[] NOT NULL DEFAULT '{}'
);
CREATE UNIQUE INDEX roles_name_key ON roles (lower(name));
CREATE UNIQUE INDEX roles_kind_key ON roles (kind) WHERE kind <> 'custom';

CREATE TABLE role_members (
    role_id bigint NOT NULL REFERENCES roles ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    PRIMARY KEY (role_id, user_id)
);
CREATE INDEX role_members_user ON role_members (user_id);

-- field is a name from the catalog, or * for all of them, also later ones.
CREATE TABLE role_access (
    role_id bigint NOT NULL REFERENCES roles ON DELETE CASCADE,
    scope   text NOT NULL CHECK (scope IN ('self', 'reports', 'below', 'department', 'everyone')),
    field   text NOT NULL,
    level   text NOT NULL CHECK (level IN ('view', 'edit')),
    PRIMARY KEY (role_id, scope, field)
);

INSERT INTO roles (kind, name, permissions) VALUES
    ('employees', 'Employees', '{}'),
    ('managers', 'Managers', '{}'),
    ('custom', 'HR', '{employees.add,lists.manage}');
-- People see their own record, without what others wrote about a change.
INSERT INTO role_access (role_id, scope, field, level)
SELECT r.id, 'self', f, 'view' FROM roles r, unnest('{firstName,middleName,lastName,preferredName,pronouns,employeeNumber,status,hireDate,originalHireDate,workEmail,workPhone,workPhoneExtension,mobilePhone,homePhone,homeEmail,linkedinUrl,birthDate,gender,marital,address1,address2,city,state,zipcode,country,jobTitle,department,division,location,supervisor,payRate,payType,paidPer,exempt,employmentHistoryStatus}'::text[]) f
WHERE r.kind = 'employees';
-- Managers see how to reach people and what they do. Not their pay or private life.
INSERT INTO role_access (role_id, scope, field, level)
SELECT r.id, 'below', f, 'view' FROM roles r, unnest('{firstName,middleName,lastName,preferredName,pronouns,employeeNumber,status,hireDate,originalHireDate,workEmail,workPhone,workPhoneExtension,mobilePhone,linkedinUrl,jobTitle,department,division,location,supervisor,employmentHistoryStatus}'::text[]) f
WHERE r.kind = 'managers';
INSERT INTO role_access (role_id, scope, field, level) SELECT id, 'everyone', '*', 'edit' FROM roles WHERE name = 'HR';

-- BambooHR's API has numbers for accounts.
ALTER TABLE users ADD COLUMN number bigint GENERATED ALWAYS AS IDENTITY UNIQUE;
