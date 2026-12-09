INSERT INTO payments (
    owner_id,
    delegate_id,
    account_id,
    amount_pence,
    currency_code,
    initiated_by_user_id,
    recipient_name,
    recipient_account,
    reference,
    status
)
VALUES (
    @owner_id,
    @delegate_id,
    @account_id,
    @amount_pence,
    'GBP',
    @initiated_by_user_id,
    @recipient_name,
    @recipient_account,
    NULLIF(@reference, ''),
    @status
)
RETURNING
    id::text,
    owner_id::text,
    delegate_id::text,
    account_id::text,
    amount_pence,
    currency_code,
    initiated_by_user_id::text,
    recipient_name,
    recipient_account,
    COALESCE(reference, ''),
    status::text,
    created_at;
