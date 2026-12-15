-- The first schema: one inbound text to one reply. Every row carries tenant_id, and every
-- row below the brand carries brand_id, so tenants can later be isolated by policy or moved
-- to their own database. Ids are UUIDv7, made by the application. Nothing here needs a
-- Postgres newer than 16.

create table tenants (
    id         uuid primary key,
    name       text not null,
    created_at timestamptz not null default now()
);

-- A brand's handoff words are data, so each brand can tune them without a code change.
create table brands (
    id            uuid primary key,
    tenant_id     uuid not null references tenants (id),
    name          text not null,
    handoff_words text[] not null default array['agent', 'human'],
    created_at    timestamptz not null default now()
);

-- The numbers a brand sends from. A number belongs to one brand.
create table brand_numbers (
    number     text primary key,
    tenant_id  uuid not null references tenants (id),
    brand_id   uuid not null references brands (id),
    created_at timestamptz not null default now()
);

-- One conversation per brand and customer number. Only the states this step uses are
-- allowed; later states arrive with the steps that use them. version rises on every change
-- of state, so a sender can tell the state moved after it read it.
create table conversations (
    id              uuid primary key,
    tenant_id       uuid not null references tenants (id),
    brand_id        uuid not null references brands (id),
    customer_number text not null,
    state           text not null default 'ai' check (state in ('ai', 'waiting')),
    version         bigint not null default 1,
    created_at      timestamptz not null default now(),
    unique (brand_id, customer_number)
);

-- Inbound messages. The provider's message id is unique, so a retried webhook can't store
-- the same message twice.
create table messages (
    id                  uuid primary key,
    tenant_id           uuid not null references tenants (id),
    brand_id            uuid not null references brands (id),
    conversation_id     uuid not null references conversations (id),
    provider_message_id text not null unique,
    body                text not null,
    received_at         timestamptz not null default now()
);

-- The queue: one job per inbound message, written in the message's transaction. seq gives
-- the arrival order within a conversation; a claimed job holds a lease until lease_until.
create table jobs (
    id              uuid primary key,
    seq             bigint generated always as identity,
    tenant_id       uuid not null references tenants (id),
    brand_id        uuid not null references brands (id),
    conversation_id uuid not null references conversations (id),
    message_id      uuid not null unique references messages (id),
    status          text not null default 'pending' check (status in ('pending', 'done')),
    lease_until     timestamptz,
    attempts        integer not null default 0,
    created_at      timestamptz not null default now()
);
create index jobs_pending_by_conversation on jobs (conversation_id, seq) where status = 'pending';

-- An opt-out covers every number of the brand, for one customer number.
create table opt_outs (
    tenant_id       uuid not null references tenants (id),
    brand_id        uuid not null references brands (id),
    customer_number text not null,
    created_at      timestamptz not null default now(),
    primary key (brand_id, customer_number)
);

-- Replies. reply_to is unique: one reply per inbound message, so a redelivered job finds the
-- reply already recorded and sends nothing new.
create table outbound_messages (
    id              uuid primary key,
    tenant_id       uuid not null references tenants (id),
    brand_id        uuid not null references brands (id),
    conversation_id uuid not null references conversations (id),
    reply_to        uuid not null unique references messages (id),
    from_number     text not null,
    to_number       text not null,
    body            text not null,
    created_at      timestamptz not null default now()
);
