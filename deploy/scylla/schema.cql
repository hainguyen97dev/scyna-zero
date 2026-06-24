-- ScyllaDB schema for the auth service (P1).
--
-- Run with:
--   docker exec -i scylla cqlsh < deploy/scylla/schema.cql
--
-- Or from outside the container:
--   cqlsh 127.0.0.1 9042 -f deploy/scylla/schema.cql

-- Auth keyspace: user credentials + token state.
-- SimpleStrategy + RF=1 is fine for the POC; production should use
-- NetworkTopologyStrategy + RF=3 across AZs.
CREATE KEYSPACE IF NOT EXISTS auth_ks
  WITH REPLICATION = { 'class': 'SimpleStrategy', 'replication_factor': 1 };

USE auth_ks;

-- Users table. id is the partition key; email is unique-indexed so the
-- login flow can look up by email cheaply. created_at is set on insert
-- and never updated, so we don't need a TTL.
CREATE TABLE IF NOT EXISTS users (
  id text PRIMARY KEY,
  email text,
  password_hash text,
  scope text,
  created_at timestamp
);

CREATE INDEX IF NOT EXISTS users_email_idx ON users (email);
