-- When the provider confirmed an outbound message. A redelivered job finds it set and
-- doesn't call the provider again; while it is empty, the send is retried with the same
-- idempotency key, so the provider drops a repeat.
alter table outbound_messages add column sent_at timestamptz;
