SELECT COALESCE(SUM(amount_pence), 0)::BIGINT
FROM payments
WHERE owner_id = @owner_id
  AND delegate_id = @delegate_id
  AND initiated_by_user_id = @delegate_id
  AND currency_code = 'GBP'
  AND created_at >= @day_start
  AND created_at < @day_end
  AND status IN ('pending_review', 'approved', 'executed', 'submitted');
