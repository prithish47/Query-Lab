CREATE TABLE ql_tickets (
    id integer PRIMARY KEY,
    account_id integer NOT NULL,
    opened_at timestamp NOT NULL,
    priority integer NOT NULL,
    subject text NOT NULL
);
INSERT INTO ql_tickets
SELECT id, 1 + id % 20,
       timestamp '2024-04-01' + (id % 480) * interval '1 hour',
       id % 3,
       'Synthetic ticket ' || id
FROM generate_series(1, 40000) AS id;
CREATE INDEX ql_tickets_account_opened ON ql_tickets (account_id, opened_at);
VACUUM (ANALYZE) ql_tickets;
