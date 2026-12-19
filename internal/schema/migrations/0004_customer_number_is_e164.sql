-- A customer's number is in E.164 format: "+", then up to 15 digits, the first not 0. Opt-outs
-- and conversations are matched by it, so one number must always be written one way. A brand's
-- numbers are not checked, since they may be short codes. If a stored number doesn't fit, this
-- stops with nothing changed, rather than guess what the number should be.
alter table conversations add constraint customer_number_is_e164
    check (customer_number ~ '^\+[1-9][0-9]{1,14}$');
