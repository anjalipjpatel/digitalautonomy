SELECT user_id::text
FROM bank_accounts
WHERE id = @account_id
  AND user_id IS NOT NULL
FOR SHARE;
