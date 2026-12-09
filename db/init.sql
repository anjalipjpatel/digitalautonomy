-- Initialisation queries for the database schema.


-- Install pgcrypto for gen_random_uuid() method
CREATE EXTENSION IF NOT EXISTS pgcrypto;


-- Types
CREATE TYPE user_role AS ENUM ('vulnerable_owner', 'delegate', 'admin');
CREATE TYPE delegation_status AS ENUM ('pending', 'active', 'expired', 'revoked');
CREATE TYPE payment_status AS ENUM ('pending_review', 'approved', 'denied', 'executed', 'failed', 'submitted');

-- Tables
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email VARCHAR(255) UNIQUE NOT NULL,
    hashed_password VARCHAR(255) NOT NULL,
    name VARCHAR(255) NOT NULL,
    role user_role NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE delegation_links (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    primary_user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    delegate_user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    valid_from TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    valid_until TIMESTAMP WITH TIME ZONE,
    status delegation_status,
    permissions TEXT[] NOT NULL DEFAULT '{}',
    max_tx_threshold_minor BIGINT,
    daily_cap_minor BIGINT,
    limits_currency_code VARCHAR(3),
    primary_payment_approval_mode TEXT NOT NULL DEFAULT 'all',
    primary_payment_approval_threshold_minor BIGINT,
    primary_payment_approval_currency_code VARCHAR(3),
    CONSTRAINT delegation_limits_nonnegative CHECK (
        (max_tx_threshold_minor IS NULL AND daily_cap_minor IS NULL AND limits_currency_code IS NULL)
        OR
        (
            max_tx_threshold_minor IS NOT NULL AND max_tx_threshold_minor >= 0
            AND daily_cap_minor IS NOT NULL AND daily_cap_minor >= 0
            AND limits_currency_code IS NOT NULL
            AND limits_currency_code = 'GBP'
        )
    ),
    CONSTRAINT primary_payment_approval_settings_valid CHECK (
        (
            primary_payment_approval_mode = 'all'
            AND primary_payment_approval_threshold_minor IS NULL
            AND primary_payment_approval_currency_code IS NULL
        )
        OR
        (
            primary_payment_approval_mode = 'above_threshold'
            AND primary_payment_approval_threshold_minor IS NOT NULL
            AND primary_payment_approval_threshold_minor >= 0
            AND primary_payment_approval_currency_code IS NOT NULL
            AND primary_payment_approval_currency_code = 'GBP'
        )
        OR (
            primary_payment_approval_mode = 'none'
            AND primary_payment_approval_threshold_minor IS NULL
            AND primary_payment_approval_currency_code IS NULL
        )
    ),
    CONSTRAINT unique_delegation UNIQUE (primary_user_id, delegate_user_id)
);

CREATE TABLE bank_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    account_number_masked VARCHAR(50) NOT NULL,
    bank_name VARCHAR(100) NOT NULL,
    balance NUMERIC(12, 2) NOT NULL DEFAULT 0.00,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE payments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id UUID REFERENCES users(id) ON DELETE CASCADE,
    delegate_id UUID REFERENCES users(id) ON DELETE CASCADE,
    account_id UUID REFERENCES bank_accounts(id),
    amount_pence BIGINT NOT NULL,
    currency_code VARCHAR(3),
    initiated_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    recipient_name VARCHAR(255) NOT NULL,
    recipient_account VARCHAR(255) NOT NULL,
    reference VARCHAR(255),
    status payment_status DEFAULT 'pending_review',
    provider_payment_id TEXT NULL,
    provider_consent_id TEXT NULL,
    provider_status TEXT NULL,
    provider_status_reason TEXT NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT payment_currency_code_valid CHECK (
        currency_code IS NULL OR currency_code = 'GBP'
    ),
    CONSTRAINT payment_amount_pence_nonnegative CHECK (
        amount_pence >= 0
    ),
    CONSTRAINT payment_initiator_is_participant CHECK (
        initiated_by_user_id IS NULL
        OR initiated_by_user_id = owner_id
        OR initiated_by_user_id = delegate_id
    ),
    CONSTRAINT payment_currency_required_for_initiator CHECK (
        initiated_by_user_id IS NULL OR currency_code IS NOT NULL
    )
);

CREATE INDEX payments_daily_spend_lookup
    ON payments (owner_id, delegate_id, created_at, status);

CREATE TABLE audits (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    action VARCHAR(100) NOT NULL,
    entity_type VARCHAR(50) NOT NULL,
    entity_id UUID NULL,
    ip_address VARCHAR(45),
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- TOOD: mechanism for auto cleanup of sessions
CREATE TABLE sessions (
    token_hash BYTEA PRIMARY KEY,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    expires_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    revoked BOOLEAN DEFAULT FALSE
);
