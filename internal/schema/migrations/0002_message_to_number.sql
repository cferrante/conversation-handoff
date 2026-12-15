-- The number each inbound message was sent to, so the reply goes out from the same number:
-- a brand can send from several. Added as its own migration because 0001 is already
-- applied wherever the schema exists; a migration is never changed once shared.
alter table messages add column to_number text not null default '';
alter table messages alter column to_number drop default;
