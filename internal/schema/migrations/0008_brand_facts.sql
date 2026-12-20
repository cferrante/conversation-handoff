-- What a brand has said about itself: all the AI may answer from. One row per fact, with a
-- short name, unique in its brand, that an answer gives to say which facts it used. Like
-- handoff words, facts are data, so they change without a release.
create table brand_facts (
    id         uuid primary key,
    tenant_id  uuid not null references tenants (id),
    brand_id   uuid not null references brands (id),
    name       text not null check (name ~ '\S'),
    body       text not null check (body ~ '\S'),
    created_at timestamptz not null default now(),
    unique (brand_id, name)
);
