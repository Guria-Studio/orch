-- fixture: a NOT NULL column with no default; an older INSERT omits it and fails. Must be rejected.
ALTER TABLE attempts ADD COLUMN x TEXT NOT NULL;
