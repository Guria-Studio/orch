-- fixture: new tables and indexes are additive. Accepted.
-- A comment that says DROP TABLE x or RENAME TO y is not a statement.
CREATE TABLE IF NOT EXISTS t (a TEXT NOT NULL, b TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS t_a ON t(a);
DROP INDEX IF EXISTS old_idx;
