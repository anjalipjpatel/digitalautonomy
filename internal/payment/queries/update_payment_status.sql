UPDATE payments
SET status = @status
WHERE id = @payment_id
  AND status = 'pending_review';
