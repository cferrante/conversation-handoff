-- How many tries of a job failed, apart from attempts, which counts every claim, hand-backs
-- included. held_until keeps a job back for a while. Until now a hold was stored as a lease, so
-- one that ended looked the same as a worker that had crashed. A job held back that way when
-- this is applied is counted as failed once.
alter table jobs add column failures integer not null default 0;
alter table jobs add column held_until timestamptz;
