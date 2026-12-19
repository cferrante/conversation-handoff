-- When the conversation last moved to waiting. It can't be worked out from handoffs: one that
-- was waiting before reasons were kept has no row for its start, and its customer's next request
-- for a person would pass for it. Those stay empty, since when they started isn't known.
alter table conversations add column waiting_since timestamptz;
