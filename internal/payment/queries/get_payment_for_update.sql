SELECT
    id::text,
    COALESCE(owner_id::text, ''),
    delegate_id::text,
    account_id::text,
    amount_pence,
    COALESCE(currency_code, ''),
    COALESCE(initiated_by_user_id::text, ''),
    recipient_name,
    recipient_account,
    COALESCE(reference, ''),
    status::text,
    created_at
FROM payments
WHERE id = @payment_id
FOR UPDATE;
