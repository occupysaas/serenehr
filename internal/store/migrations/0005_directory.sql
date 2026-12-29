-- A photo is made again from what was uploaded, once for each size, so nothing else that
-- was in the file is kept, such as where it was taken.
CREATE TABLE photos (
    employee_id bigint NOT NULL REFERENCES employees ON DELETE CASCADE,
    size        text NOT NULL,
    data        bytea NOT NULL,
    -- Part of the address, so that browsers may keep a photo until there is another.
    version     text NOT NULL,
    PRIMARY KEY (employee_id, size)
);

-- What everyone who works here sees of everyone else, in the directory only.
CREATE TABLE directory_fields (field text PRIMARY KEY);
INSERT INTO directory_fields SELECT unnest('{photoUrl,pronouns,jobTitle,department,location,supervisor,workEmail,workPhone,workPhoneExtension}'::text[]);

INSERT INTO role_access (role_id, scope, field, level)
SELECT id, 'self', 'photoUrl', 'edit' FROM roles WHERE kind = 'employees'
UNION ALL SELECT id, 'below', 'photoUrl', 'view' FROM roles WHERE kind = 'managers';
