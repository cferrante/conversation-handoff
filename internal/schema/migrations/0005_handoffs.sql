-- Why a conversation waits for a person: one row per message that sent it there. message_id is
-- unique, so a message hands off at most once however often its job runs, and the AI never
-- answers a message that has a row. The error is kept only for a message that failed.
create table handoffs (
    id              uuid primary key,
    tenant_id       uuid not null references tenants (id),
    brand_id        uuid not null references brands (id),
    conversation_id uuid not null references conversations (id),
    message_id      uuid not null unique references messages (id),
    reason          text not null check (reason in ('asked', 'possible_opt_out', 'failed')),
    error           text,
    created_at      timestamptz not null default now(),
    constraint error_only_when_failed check ((reason = 'failed') = (error is not null))
);
create index handoffs_by_conversation on handoffs (conversation_id);
