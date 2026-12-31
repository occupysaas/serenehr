-- Who imported people from a file, and how many. The file, its name and its values aren't kept.
CREATE TABLE imports (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id  uuid REFERENCES users ON DELETE SET NULL,
    at       timestamptz NOT NULL DEFAULT now(),
    added    integer NOT NULL,
    changed  integer NOT NULL,
    same     integer NOT NULL,
    left_out integer NOT NULL,
    -- The names of the file's columns with what they were matched with, for the next file.
    columns  jsonb NOT NULL
);
