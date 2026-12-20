-- The messages of a conversation that are still unanswered are found by the order of their jobs,
-- done ones included. The first migration's index holds only pending jobs.
create index jobs_by_conversation on jobs (conversation_id, seq);
