UPDATE payments
SET status = @status,
    provider_payment_id = @provider_payment_id,
    provider_consent_id = @provider_consent_id,
    provider_status = @provider_status,
    provider_status_reason = NULLIF(@provider_status_reason, '')
WHERE id = @payment_id
  AND status = 'approved';