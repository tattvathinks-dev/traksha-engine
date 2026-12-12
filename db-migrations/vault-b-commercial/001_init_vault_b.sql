-- VAULT B: traksha_commercial_cloud (Zero PII - Enterprise Dataset & Compute Pool)
CREATE EXTENSION IF NOT EXISTS "pgcrypto";
CREATE EXTENSION IF NOT EXISTS "postgis";

CREATE TABLE IF NOT EXISTS geo_missions (
    mission_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    b2b_client_id UUID NOT NULL,
    category VARCHAR(32) NOT NULL DEFAULT 'STOREFRONT',
    title TEXT NOT NULL DEFAULT 'Verification mission',
    description TEXT NOT NULL DEFAULT '',
    target_location GEOGRAPHY(Point, 4326) NOT NULL,
    radius_meters INT NOT NULL DEFAULT 50 CHECK (radius_meters BETWEEN 1 AND 5000),
    payout_inr NUMERIC(8,2) NOT NULL CHECK (payout_inr BETWEEN 25.00 AND 60.00),
    expires_at TIMESTAMPTZ NOT NULL
);
ALTER TABLE geo_missions
    ADD COLUMN IF NOT EXISTS category VARCHAR(32) NOT NULL DEFAULT 'STOREFRONT',
    ADD COLUMN IF NOT EXISTS title TEXT NOT NULL DEFAULT 'Verification mission',
    ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_geo_missions_loc ON geo_missions USING GIST (target_location);

-- Commercial proofs contain no contributor identity, assignment, or raw GPS coordinates.
CREATE TABLE IF NOT EXISTS geo_verification_proofs (
    proof_uuid UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    mission_id UUID NOT NULL REFERENCES geo_missions(mission_id),
    image_sha256 CHAR(64) NOT NULL CHECK (image_sha256 ~ '^[0-9a-f]{64}$'),
    proof_sha256 CHAR(64) NOT NULL UNIQUE CHECK (proof_sha256 ~ '^[0-9a-f]{64}$'),
    pii_blurred BOOLEAN NOT NULL CHECK (pii_blurred = TRUE),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_geo_proofs_mission_created
    ON geo_verification_proofs(mission_id, created_at DESC);

CREATE OR REPLACE FUNCTION prevent_geo_proof_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'geo verification proofs are immutable';
END;
$$;

DROP TRIGGER IF EXISTS trg_geo_verification_proofs_immutable ON geo_verification_proofs;
CREATE TRIGGER trg_geo_verification_proofs_immutable
    BEFORE UPDATE OR DELETE ON geo_verification_proofs
    FOR EACH ROW EXECUTE FUNCTION prevent_geo_proof_mutation();

CREATE TABLE IF NOT EXISTS voice_dataset_items (
    clip_uuid UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    prompt_id VARCHAR(64) NOT NULL,
    language_dialect VARCHAR(24) NOT NULL,
    domain_category VARCHAR(48) NOT NULL,
    duration_seconds NUMERIC(6,2) NOT NULL CHECK (duration_seconds BETWEEN 5.00 AND 60.00),
    snr_db NUMERIC(5,2) NOT NULL CHECK (snr_db >= 18.00),
    pii_scrubbed BOOLEAN NOT NULL DEFAULT FALSE,
    anti_deepfake_score NUMERIC(4,3) NOT NULL CHECK (anti_deepfake_score BETWEEN 0.850 AND 1.000),
    clean_audio_uri TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS compute_tasks (
    task_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    b2b_job_id UUID NOT NULL,
    job_type VARCHAR(48) NOT NULL,
    title TEXT NOT NULL DEFAULT 'Verification job',
    description TEXT NOT NULL DEFAULT '',
    benchmark_input TEXT NOT NULL,
    expected_output_sha256 CHAR(64) NOT NULL CHECK (expected_output_sha256 ~ '^[0-9a-f]{64}$'),
    payout_inr NUMERIC(8,2) NOT NULL CHECK (payout_inr BETWEEN 5.00 AND 15.00),
    requires_charging BOOLEAN NOT NULL DEFAULT TRUE,
    min_battery_pct INT NOT NULL DEFAULT 40 CHECK (min_battery_pct BETWEEN 40 AND 100),
    max_thermal_status SMALLINT NOT NULL DEFAULT 2 CHECK (max_thermal_status BETWEEN 0 AND 2),
    max_device_temp_c NUMERIC(4,1) NOT NULL DEFAULT 40.0 CHECK (max_device_temp_c BETWEEN 0.0 AND 40.0),
    wasm_binary_sha256 CHAR(64) NOT NULL CHECK (wasm_binary_sha256 ~ '^[0-9a-f]{64}$'),
    ed25519_task_signature TEXT NOT NULL,
    input_shard_uri TEXT NOT NULL,
    verified_output_uri TEXT,
    consensus_status VARCHAR(16) NOT NULL DEFAULT 'QUEUED'
        CHECK (consensus_status IN ('QUEUED', 'RUNNING', 'VERIFIED', 'REJECTED', 'FAILED')),
    expires_at TIMESTAMPTZ NOT NULL
);
ALTER TABLE compute_tasks
    ADD COLUMN IF NOT EXISTS title TEXT NOT NULL DEFAULT 'Verification job',
    ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';

-- Vault B retains only anonymous benchmark results; contributor and assignment mapping remains in Vault A.
CREATE TABLE IF NOT EXISTS compute_execution_proofs (
    proof_uuid UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id UUID NOT NULL REFERENCES compute_tasks(task_id),
    wasm_binary_sha256 CHAR(64) NOT NULL CHECK (wasm_binary_sha256 ~ '^[0-9a-f]{64}$'),
    output_sha256 CHAR(64) NOT NULL CHECK (output_sha256 ~ '^[0-9a-f]{64}$'),
    consensus_status VARCHAR(16) NOT NULL CHECK (consensus_status = 'VERIFIED'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_compute_proofs_task_created
    ON compute_execution_proofs(task_id, created_at DESC);

CREATE OR REPLACE FUNCTION prevent_compute_proof_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'compute execution proofs are immutable';
END;
$$;

DROP TRIGGER IF EXISTS trg_compute_execution_proofs_immutable ON compute_execution_proofs;
CREATE TRIGGER trg_compute_execution_proofs_immutable
    BEFORE UPDATE OR DELETE ON compute_execution_proofs
    FOR EACH ROW EXECUTE FUNCTION prevent_compute_proof_mutation();
