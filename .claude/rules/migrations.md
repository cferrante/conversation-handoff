---
paths:
  - "internal/schema/migrations/**"
---

# Migrations

- A migration is never changed once it is shared: a change to the schema is a new file,
  numbered one higher (`NNNN_short_name.sql`).
- Each file runs in its own transaction and is recorded in `schema_migrations`, so it runs
  once wherever the schema exists.
- A `not null` column added to a table that may hold rows is added with a default, which is
  then dropped in the same file (see `0002_message_to_number.sql`).
- Use nothing newer than PostgreSQL 16: CI runs 16, local machines may run newer.
- `docs/data-model.md` changes in the same commit, to match what the migrations create.
- A new column or table updates the test fixtures that insert into it, in the same commit.
