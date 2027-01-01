-- A coursework ID is unique within its course. Attachments belong to the
-- same snapshot as the assignment and contain only metadata.
CREATE TABLE classroom_assignments (
    course_id         TEXT NOT NULL CHECK (length(trim(course_id)) > 0),
    id                TEXT NOT NULL CHECK (length(trim(id)) > 0),
    title             TEXT NOT NULL,
    url               TEXT NOT NULL,
    submission_state  TEXT NOT NULL,
    due_utc           INTEGER,
    due_nanos         INTEGER NOT NULL CHECK (due_nanos BETWEEN 0 AND 999999999),
    attachments_json  TEXT NOT NULL,
    PRIMARY KEY (course_id, id)
) WITHOUT ROWID;
