-- 018_events_task_index.sql — an index to find a task's events by.
--
-- events had one index on (run_id, ts) and one on (project_id, ts), so asking
-- for the newest event of a few tasks (LastEventByTask) read every event of
-- the project. What needs a person is asked for every project every few
-- seconds, and an event log only grows. With this one the query reads the
-- entries of the tasks it is asked about; the rowid each entry carries is the
-- event's id, so the newest is found without reading a row.
--
-- Go-only, like 006 to 017.
--
-- Compatibility: SQLite >= 3.32. No RETURNING, STRICT, or GENERATED.

PRAGMA user_version = 18;

CREATE INDEX IF NOT EXISTS idx_events_project_task ON events(project_id, task_id);
