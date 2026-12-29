CREATE TABLE ql_events (tenant integer NOT NULL, payload text NOT NULL);
INSERT INTO ql_events
SELECT CASE WHEN id <= 25 THEN 2 ELSE 1 END, repeat('x', 100)
FROM generate_series(1, 50000) AS id;
CREATE INDEX ql_events_tenant ON ql_events (tenant);
ANALYZE ql_events;
