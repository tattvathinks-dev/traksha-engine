-- VAULT A: traksha_identity_vault (Strictly Air-Gapped from B2B Buyers)
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE IF NOT EXISTS users (
    user_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    phone_sha256 CHAR(64) UNIQUE NOT NULL,
    device_hardware_hash CHAR(64) UNIQUE NOT NULL,
    upi_vpa_encrypted BYTEA,
    trust_score NUMERIC(4,2) DEFAULT 100.00,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS ip_assignments (
    assignment_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(user_id),
    commercial_item_uuid UUID NOT NULL,
    agreement_version VARCHAR(32) NOT NULL DEFAULT 'TRAKSHA-IP-v1.0-IN',
    otp_verified_at TIMESTAMPTZ NOT NULL,
    client_ip INET NOT NULL,
    play_integrity_token_hash CHAR(64) NOT NULL,
    consent_voiceprint_uri TEXT NOT NULL,
    signed_contract_sha256 CHAR(64) NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE OR REPLACE FUNCTION prevent_ip_assignment_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'ip assignment receipts are immutable';
END;
$$;

DROP TRIGGER IF EXISTS trg_ip_assignments_immutable ON ip_assignments;
CREATE TRIGGER trg_ip_assignments_immutable
    BEFORE UPDATE OR DELETE ON ip_assignments
    FOR EACH ROW EXECUTE FUNCTION prevent_ip_assignment_mutation();

CREATE TABLE IF NOT EXISTS wallet_ledger (
    txn_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(user_id),
    engine_source VARCHAR(16) NOT NULL CHECK (engine_source IN ('GEO', 'VOICE', 'COMPUTE', 'PAYOUT')),
    amount_inr NUMERIC(10,2) NOT NULL,
    status VARCHAR(16) NOT NULL CONSTRAINT wallet_ledger_status_check
        CHECK (status IN ('PENDING', 'PROCESSING', 'CLEARED', 'PAID', 'REJECTED')),
    upi_utr_reference VARCHAR(64),
    upi_id_encrypted BYTEA,
    upi_id_masked TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE wallet_ledger
    ADD COLUMN IF NOT EXISTS upi_id_encrypted BYTEA,
    ADD COLUMN IF NOT EXISTS upi_id_masked TEXT;
ALTER TABLE wallet_ledger
    DROP CONSTRAINT IF EXISTS wallet_ledger_status_check;
ALTER TABLE wallet_ledger
    ADD CONSTRAINT wallet_ledger_status_check
        CHECK (status IN ('PENDING', 'PROCESSING', 'CLEARED', 'PAID', 'REJECTED'));
CREATE INDEX IF NOT EXISTS idx_wallet_ledger_user_created
    ON wallet_ledger(user_id, created_at DESC);

-- Each ledger transaction must also write matching debit and credit journal rows
-- within the same database transaction. Repository implementations validate the
-- sum of both sides before committing.
CREATE TABLE IF NOT EXISTS wallet_journal_entries (
    entry_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    txn_id UUID NOT NULL REFERENCES wallet_ledger(txn_id),
    account_code VARCHAR(96) NOT NULL,
    entry_side VARCHAR(6) NOT NULL CHECK (entry_side IN ('DEBIT', 'CREDIT')),
    amount_inr NUMERIC(10,2) NOT NULL CHECK (amount_inr > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_wallet_journal_txn ON wallet_journal_entries(txn_id);

-- Vault A alone retains the user-to-clip relationship for payout and personal audit.
-- Vault B voice_dataset_items intentionally has no user_id or assignment_id.
CREATE TABLE IF NOT EXISTS voice_submission_audits (
    audit_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(user_id),
    assignment_id UUID NOT NULL UNIQUE REFERENCES ip_assignments(assignment_id),
    clip_uuid UUID NOT NULL,
    audio_sha256 CHAR(64) NOT NULL,
    audit_sha256 CHAR(64) NOT NULL UNIQUE,
    payout_txn_id UUID NOT NULL REFERENCES wallet_ledger(txn_id),
    payout_amount_inr NUMERIC(10,2) NOT NULL CHECK (payout_amount_inr BETWEEN 15.00 AND 40.00),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_voice_audits_user_created
    ON voice_submission_audits(user_id, created_at DESC);

CREATE OR REPLACE FUNCTION prevent_audit_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'audit records are immutable';
END;
$$;

DROP TRIGGER IF EXISTS trg_voice_submission_audits_immutable ON voice_submission_audits;
CREATE TRIGGER trg_voice_submission_audits_immutable
    BEFORE UPDATE OR DELETE ON voice_submission_audits
    FOR EACH ROW EXECUTE FUNCTION prevent_audit_mutation();

CREATE TABLE IF NOT EXISTS geo_submission_audits (
    audit_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(user_id),
    assignment_id UUID NOT NULL UNIQUE REFERENCES ip_assignments(assignment_id),
    mission_id UUID NOT NULL,
    proof_uuid UUID NOT NULL,
    image_sha256 CHAR(64) NOT NULL,
    proof_sha256 CHAR(64) NOT NULL UNIQUE,
    payout_txn_id UUID NOT NULL REFERENCES wallet_ledger(txn_id),
    payout_amount_inr NUMERIC(10,2) NOT NULL CHECK (payout_amount_inr BETWEEN 25.00 AND 60.00),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, mission_id)
);
CREATE INDEX IF NOT EXISTS idx_geo_audits_user_created
    ON geo_submission_audits(user_id, created_at DESC);

DROP TRIGGER IF EXISTS trg_geo_submission_audits_immutable ON geo_submission_audits;
CREATE TRIGGER trg_geo_submission_audits_immutable
    BEFORE UPDATE OR DELETE ON geo_submission_audits
    FOR EACH ROW EXECUTE FUNCTION prevent_audit_mutation();

CREATE TABLE IF NOT EXISTS sandbox_status_audits (
    audit_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(user_id),
    assignment_id UUID NOT NULL UNIQUE REFERENCES ip_assignments(assignment_id),
    task_id UUID NOT NULL,
    proof_uuid UUID NOT NULL,
    wasm_binary_sha256 CHAR(64) NOT NULL,
    output_sha256 CHAR(64) NOT NULL,
    payout_txn_id UUID NOT NULL REFERENCES wallet_ledger(txn_id),
    payout_amount_inr NUMERIC(10,2) NOT NULL CHECK (payout_amount_inr BETWEEN 5.00 AND 15.00),
    consensus_status VARCHAR(16) NOT NULL CHECK (consensus_status = 'VERIFIED'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, task_id)
);
CREATE INDEX IF NOT EXISTS idx_sandbox_audits_user_created
    ON sandbox_status_audits(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_sandbox_audits_proof
    ON sandbox_status_audits(proof_uuid);
DROP TRIGGER IF EXISTS trg_sandbox_status_audits_immutable ON sandbox_status_audits;
CREATE TRIGGER trg_sandbox_status_audits_immutable
    BEFORE UPDATE OR DELETE ON sandbox_status_audits
    FOR EACH ROW EXECUTE FUNCTION prevent_audit_mutation();
