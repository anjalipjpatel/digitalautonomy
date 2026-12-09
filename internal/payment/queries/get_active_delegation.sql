SELECT
    id::text,
    primary_user_id::text,
    delegate_user_id::text,
    status::text,
    permissions,
    valid_from,
    valid_until,
    max_tx_threshold_minor,
    daily_cap_minor,
    limits_currency_code,
    primary_payment_approval_mode,
    primary_payment_approval_threshold_minor,
    primary_payment_approval_currency_code
FROM delegation_links
WHERE primary_user_id = @owner_id
  AND delegate_user_id = @delegate_id
  AND status = 'active'
FOR UPDATE;
