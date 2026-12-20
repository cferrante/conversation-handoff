-- A fourth reason: the AI has no answer for the message in the brand's facts. Every row saved
-- before this has one of the first three, so none can break the new check.
alter table handoffs
    drop constraint handoffs_reason_check,
    add constraint handoffs_reason_check
        check (reason in ('asked', 'possible_opt_out', 'failed', 'no_answer'));
