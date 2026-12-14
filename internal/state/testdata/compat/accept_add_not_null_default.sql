-- fixture: NOT NULL with a default is what older statements survive. Accepted.
ALTER TABLE attempts ADD COLUMN x TEXT NOT NULL DEFAULT '';
ALTER TABLE attempts ADD COLUMN y INTEGER;
