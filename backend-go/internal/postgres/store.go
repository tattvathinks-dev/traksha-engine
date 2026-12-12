package postgres

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/tattvashila-labs/traksha-backend/internal/archive"
	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/compute"
	"github.com/tattvashila-labs/traksha-backend/internal/geo"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/legal"
	"github.com/tattvashila-labs/traksha-backend/internal/voice"
	"github.com/tattvashila-labs/traksha-backend/internal/wallet"
)

type Store struct {
	vaultA        *sql.DB
	vaultB        *sql.DB
	encryptionKey []byte
}

func NewStore(ctx context.Context, vaultAURL, vaultBURL string) (*Store, error) {
	vaultAURL = strings.TrimSpace(vaultAURL)
	vaultBURL = strings.TrimSpace(vaultBURL)
	if vaultAURL == "" || vaultBURL == "" {
		return nil, errors.New("both Vault A and Vault B database URLs are required")
	}
	vaultAConfig, err := pgx.ParseConfig(vaultAURL)
	if err != nil {
		return nil, fmt.Errorf("parse Vault A database URL: %w", err)
	}
	vaultBConfig, err := pgx.ParseConfig(vaultBURL)
	if err != nil {
		return nil, fmt.Errorf("parse Vault B database URL: %w", err)
	}
	if strings.EqualFold(vaultAConfig.Host, vaultBConfig.Host) &&
		vaultAConfig.Port == vaultBConfig.Port &&
		strings.EqualFold(vaultAConfig.Database, vaultBConfig.Database) {
		return nil, errors.New("Vault A and Vault B must use different PostgreSQL database targets")
	}

	vaultA, err := sql.Open("pgx", vaultAURL)
	if err != nil {
		return nil, fmt.Errorf("open Vault A database: %w", err)
	}
	vaultB, err := sql.Open("pgx", vaultBURL)
	if err != nil {
		_ = vaultA.Close()
		return nil, fmt.Errorf("open Vault B database: %w", err)
	}

	key, err := encryptionKey()
	if err != nil {
		_ = vaultA.Close()
		_ = vaultB.Close()
		return nil, err
	}
	store := &Store{
		vaultA:        vaultA,
		vaultB:        vaultB,
		encryptionKey: key,
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := vaultA.PingContext(pingCtx); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("connect to Vault A database: %w", err)
	}
	if err := vaultB.PingContext(pingCtx); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("connect to Vault B database: %w", err)
	}
	environment := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if environment == "" || environment == "development" || environment == "local" {
		if err := store.seedCommercialData(pingCtx); err != nil {
			_ = store.Close()
			return nil, fmt.Errorf("seed Vault B demo catalog: %w", err)
		}
	}
	return store, nil
}

func (store *Store) Close() error {
	errA := store.vaultA.Close()
	errB := store.vaultB.Close()
	return errors.Join(errA, errB)
}

func encryptionKey() ([]byte, error) {
	secret := os.Getenv("VAULT_A_ENCRYPTION_KEY")
	if secret == "" {
		secret = os.Getenv("SESSION_SIGNING_KEY")
	}
	if secret != "" {
		key := sha256.Sum256([]byte("traksha-vault-a-upi-encryption-v1|" + secret))
		return key[:], nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate Vault A encryption key: %w", err)
	}
	return key, nil
}

func (store *Store) FindOrCreateUser(ctx context.Context, phoneSHA256, deviceHardwareHash string, createdAt time.Time) (auth.User, error) {
	phoneSHA256 = strings.ToLower(phoneSHA256)
	deviceHardwareHash = strings.ToLower(deviceHardwareHash)

	tx, err := store.vaultA.BeginTx(ctx, nil)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO users (phone_sha256, device_hardware_hash, created_at)
		VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING`, phoneSHA256, deviceHardwareHash, createdAt.UTC())
	if err != nil {
		return auth.User{}, fmt.Errorf("create or find user in Vault A: %w", err)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT user_id::text, btrim(phone_sha256), btrim(device_hardware_hash), created_at
		FROM users
		WHERE phone_sha256 = $1 OR device_hardware_hash = $2`, phoneSHA256, deviceHardwareHash)
	if err != nil {
		return auth.User{}, fmt.Errorf("look up user in Vault A: %w", err)
	}
	defer rows.Close()
	var matches []auth.User
	for rows.Next() {
		var user auth.User
		if err := rows.Scan(&user.ID, &user.PhoneSHA256, &user.DeviceHardwareHash, &user.CreatedAt); err != nil {
			return auth.User{}, err
		}
		matches = append(matches, user)
	}
	if err := rows.Err(); err != nil {
		return auth.User{}, err
	}
	if err := rows.Close(); err != nil {
		return auth.User{}, err
	}
	if len(matches) != 1 ||
		!strings.EqualFold(matches[0].PhoneSHA256, phoneSHA256) ||
		!strings.EqualFold(matches[0].DeviceHardwareHash, deviceHardwareHash) {
		return auth.User{}, auth.ErrIdentityConflict
	}
	if err := tx.Commit(); err != nil {
		return auth.User{}, fmt.Errorf("commit user lookup in Vault A: %w", err)
	}
	return matches[0], nil
}

func (store *Store) SaveReceipt(ctx context.Context, receipt legal.Receipt) error {
	_, err := store.vaultA.ExecContext(ctx, `
		INSERT INTO ip_assignments (
			assignment_id, user_id, commercial_item_uuid, agreement_version,
			otp_verified_at, client_ip, play_integrity_token_hash,
			consent_voiceprint_uri, signed_contract_sha256, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		receipt.AssignmentID, receipt.UserID, receipt.CommercialItemUUID,
		receipt.AgreementVersion, receipt.OTPVerifiedAt.UTC(), receipt.ClientIP,
		receipt.PlayIntegrityTokenHash, receipt.ConsentVoiceprintURI,
		receipt.SignedContractSHA256, receipt.CreatedAt.UTC(),
	)
	if err != nil {
		return fmt.Errorf("save IP assignment in Vault A: %w", err)
	}
	return nil
}

func (store *Store) FindAssignment(ctx context.Context, userID, assignmentID string) (legal.Receipt, error) {
	receipt, err := scanReceipt(store.vaultA.QueryRowContext(ctx, receiptSelect+`
		WHERE assignment_id = $1 AND user_id = $2`, strings.ToLower(assignmentID), strings.ToLower(userID)))
	if errors.Is(err, sql.ErrNoRows) {
		return legal.Receipt{}, voice.ErrAssignmentNotFound
	}
	if err != nil {
		return legal.Receipt{}, fmt.Errorf("find IP assignment in Vault A: %w", err)
	}
	return receipt, nil
}

const receiptSelect = `
	SELECT assignment_id::text, user_id::text, commercial_item_uuid::text,
		agreement_version, otp_verified_at, client_ip::text,
		play_integrity_token_hash, consent_voiceprint_uri, signed_contract_sha256, created_at
	FROM ip_assignments `

func scanReceipt(row interface{ Scan(...any) error }) (legal.Receipt, error) {
	var receipt legal.Receipt
	err := row.Scan(
		&receipt.AssignmentID, &receipt.UserID, &receipt.CommercialItemUUID,
		&receipt.AgreementVersion, &receipt.OTPVerifiedAt, &receipt.ClientIP,
		&receipt.PlayIntegrityTokenHash, &receipt.ConsentVoiceprintURI,
		&receipt.SignedContractSHA256, &receipt.CreatedAt,
	)
	return receipt, err
}

func (store *Store) SubmitVoiceClip(
	ctx context.Context,
	userID, assignmentID string,
	clip voice.ClipRecord,
	_ []byte,
	audit voice.SubmissionAudit,
	payoutPaise int64,
) (wallet.Transaction, voice.SubmissionAudit, error) {
	if payoutPaise < 1500 || payoutPaise > 4000 {
		return wallet.Transaction{}, voice.SubmissionAudit{}, errors.New("voice prompt payout is outside the configured range")
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	txA, err := store.vaultA.BeginTx(ctx, nil)
	if err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	defer txA.Rollback()
	if err := lockUser(ctx, txA, userID); err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	if err := requireAssignment(ctx, txA, userID, assignmentID, voice.ErrAssignmentNotFound); err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	var used bool
	if err := txA.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM voice_submission_audits WHERE assignment_id = $1)`,
		strings.ToLower(assignmentID)).Scan(&used); err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	if used {
		return wallet.Transaction{}, voice.SubmissionAudit{}, voice.ErrAlreadySubmitted
	}
	if err := ensureWalletCreditCapacity(ctx, txA, userID, payoutPaise); err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}

	payout := wallet.FormatINR(payoutPaise)
	transaction := wallet.Transaction{
		ID: transactionID, UserID: userID, EngineSource: "VOICE",
		AmountINR: payout, AmountPaise: payoutPaise, Status: "CLEARED",
		CreatedAt: clip.CreatedAt.UTC(),
		Entries:   []wallet.Entry{debitEntry("VOICE", payoutPaise), creditEntry(userID, payoutPaise)},
	}
	audit.UserID = userID
	audit.PayoutTransactionID = transaction.ID
	audit.PayoutINR = payout

	if err := insertWalletTransaction(ctx, txA, transaction); err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	if _, err := txA.ExecContext(ctx, `
		INSERT INTO voice_submission_audits (
			user_id, assignment_id, clip_uuid, audio_sha256, audit_sha256,
			payout_txn_id, payout_amount_inr, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		userID, assignmentID, clip.ClipUUID, audit.AudioSHA256, audit.AuditSHA256,
		transaction.ID, payout, audit.SubmittedAt.UTC()); err != nil {
		if isUniqueViolation(err) {
			return wallet.Transaction{}, voice.SubmissionAudit{}, voice.ErrAlreadySubmitted
		}
		return wallet.Transaction{}, voice.SubmissionAudit{}, fmt.Errorf("save voice audit in Vault A: %w", err)
	}

	err = store.commitSplit(ctx, txA, func(txB *sql.Tx) error {
		// Raw audio is deliberately not persisted in either SQL vault; Vault B only receives the anonymous clip metadata.
		_, err := txB.ExecContext(ctx, `
			INSERT INTO voice_dataset_items (
				clip_uuid, prompt_id, language_dialect, domain_category,
				duration_seconds, snr_db, pii_scrubbed, anti_deepfake_score,
				clean_audio_uri, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			clip.ClipUUID, clip.PromptID, clip.LanguageDialect, clip.DomainCategory,
			clip.DurationSeconds, clip.SNRDB, clip.PIIScrubbed, clip.AntiDeepfakeScore,
			clip.CleanAudioURI, clip.CreatedAt.UTC())
		return err
	})
	if err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	return transaction, audit, nil
}

func (store *Store) ListNearby(ctx context.Context, latitude, longitude float64) ([]geo.Mission, error) {
	rows, err := store.vaultB.QueryContext(ctx, `
		SELECT mission_id::text, category, title, description,
			ST_Y(target_location::geometry), ST_X(target_location::geometry),
			radius_meters, payout_inr::text, expires_at
		FROM geo_missions
		WHERE expires_at > NOW()
		ORDER BY mission_id`)
	if err != nil {
		return nil, fmt.Errorf("list geo missions from Vault B: %w", err)
	}
	defer rows.Close()
	missions := make([]geo.Mission, 0)
	for rows.Next() {
		var mission geo.Mission
		if err := rows.Scan(
			&mission.MissionID, &mission.Category, &mission.Title, &mission.Description,
			&mission.Latitude, &mission.Longitude, &mission.RadiusMeters,
			&mission.PayoutINR, &mission.ExpiresAt,
		); err != nil {
			return nil, err
		}
		if mission.RadiusMeters < 1 || mission.RadiusMeters > geo.MaxMissionRadiusM {
			continue
		}
		distance := geo.DistanceMeters(mission.Latitude, mission.Longitude, latitude, longitude)
		if distance <= float64(mission.RadiusMeters) {
			mission.DistanceMeters = distance
			mission.PayoutPaise, err = amountPaise(mission.PayoutINR)
			if err != nil {
				return nil, fmt.Errorf("parse geo mission payout: %w", err)
			}
			missions = append(missions, mission)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	geo.SortMissions(missions)
	return missions, nil
}

func (store *Store) FindMission(ctx context.Context, missionID string) (geo.Mission, error) {
	mission, err := scanMission(store.vaultB.QueryRowContext(ctx, `
		SELECT mission_id::text, category, title, description,
			ST_Y(target_location::geometry), ST_X(target_location::geometry),
			radius_meters, payout_inr::text, expires_at
		FROM geo_missions WHERE mission_id = $1`, strings.ToLower(missionID)))
	if errors.Is(err, sql.ErrNoRows) {
		return geo.Mission{}, geo.ErrMissionNotFound
	}
	if err != nil {
		return geo.Mission{}, fmt.Errorf("find geo mission in Vault B: %w", err)
	}
	return mission, nil
}

func scanMission(row interface{ Scan(...any) error }) (geo.Mission, error) {
	var mission geo.Mission
	err := row.Scan(
		&mission.MissionID, &mission.Category, &mission.Title, &mission.Description,
		&mission.Latitude, &mission.Longitude, &mission.RadiusMeters,
		&mission.PayoutINR, &mission.ExpiresAt,
	)
	if err != nil {
		return geo.Mission{}, err
	}
	mission.PayoutPaise, err = amountPaise(mission.PayoutINR)
	return mission, err
}

func (store *Store) ListAvailableJobs(ctx context.Context, userID string) ([]compute.Job, error) {
	rows, err := store.vaultB.QueryContext(ctx, `
		SELECT task_id::text, job_type, title, description, benchmark_input,
			expected_output_sha256, wasm_binary_sha256, requires_charging,
			min_battery_pct, max_thermal_status, max_device_temp_c::float8,
			payout_inr::text, expires_at
		FROM compute_tasks
		WHERE expires_at > NOW() AND consensus_status = 'QUEUED'
		ORDER BY task_id`)
	if err != nil {
		return nil, fmt.Errorf("list compute jobs from Vault B: %w", err)
	}
	defer rows.Close()
	var jobs []compute.Job
	for rows.Next() {
		var job compute.Job
		if err := rows.Scan(
			&job.TaskID, &job.JobType, &job.Title, &job.Description, &job.InputPayload,
			&job.ExpectedOutputSHA256, &job.WasmBinarySHA256, &job.RequiresCharging,
			&job.MinBatteryPct, &job.MaxThermalStatus, &job.MaxDeviceTempC,
			&job.PayoutINR, &job.ExpiresAt,
		); err != nil {
			return nil, err
		}
		job.PayoutPaise, err = amountPaise(job.PayoutINR)
		if err != nil {
			return nil, fmt.Errorf("parse compute job payout: %w", err)
		}
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	// Contributor identity is queried only in Vault A; no user identifier is sent to Vault B.
	completedRows, err := store.vaultA.QueryContext(ctx, `
		SELECT task_id::text FROM sandbox_status_audits WHERE user_id = $1`, strings.ToLower(userID))
	if err != nil {
		return nil, fmt.Errorf("list completed compute jobs from Vault A: %w", err)
	}
	defer completedRows.Close()
	completed := make(map[string]struct{})
	for completedRows.Next() {
		var taskID string
		if err := completedRows.Scan(&taskID); err != nil {
			return nil, err
		}
		completed[strings.ToLower(taskID)] = struct{}{}
	}
	if err := completedRows.Err(); err != nil {
		return nil, err
	}
	available := jobs[:0]
	for _, job := range jobs {
		if _, done := completed[strings.ToLower(job.TaskID)]; !done {
			available = append(available, job)
		}
	}
	compute.SortJobs(available)
	return available, nil
}

func (store *Store) SubmitComputeJob(
	ctx context.Context,
	userID, assignmentID string,
	taskID, outputSHA256 string,
	isCharging bool,
	batteryPct, thermalStatus int,
	deviceTempC float64,
	createdAt time.Time,
) (wallet.Transaction, archive.SandboxStatusLog, error) {
	job, err := store.findComputeJob(ctx, taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrJobNotFound
	}
	if err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, fmt.Errorf("find compute job in Vault B: %w", err)
	}
	createdAt = createdAt.UTC()
	if !job.ExpiresAt.After(createdAt) {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrJobNotFound
	}
	if !compute.ValidateDeviceState(isCharging, batteryPct, thermalStatus, deviceTempC) {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrUnsafeDevice
	}
	if !compute.ValidateOutput(job, outputSHA256) {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrOutputMismatch
	}
	if job.PayoutPaise < compute.MinPayoutPaise || job.PayoutPaise > compute.MaxPayoutPaise {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, errors.New("compute job payout is outside the configured range")
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	proofUUID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}

	txA, err := store.vaultA.BeginTx(ctx, nil)
	if err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	defer txA.Rollback()
	if err := lockUser(ctx, txA, userID); err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	if err := requireAssignment(ctx, txA, userID, assignmentID, compute.ErrAssignmentNotFound); err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	var completed bool
	if err := txA.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM sandbox_status_audits WHERE user_id = $1 AND task_id = $2)`,
		userID, taskID).Scan(&completed); err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	var assignmentUsed bool
	if err := txA.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM sandbox_status_audits WHERE assignment_id = $1)`,
		assignmentID).Scan(&assignmentUsed); err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	if completed || assignmentUsed {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrJobAlreadyDone
	}
	if err := ensureWalletCreditCapacity(ctx, txA, userID, job.PayoutPaise); err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}

	payout := wallet.FormatINR(job.PayoutPaise)
	transaction := wallet.Transaction{
		ID: transactionID, UserID: userID, EngineSource: "COMPUTE",
		AmountINR: payout, AmountPaise: job.PayoutPaise, Status: "CLEARED", CreatedAt: createdAt,
		Entries: []wallet.Entry{debitEntry("COMPUTE", job.PayoutPaise), creditEntry(userID, job.PayoutPaise)},
	}
	logEntry := archive.SandboxStatusLog{
		UserID: userID, AssignmentID: assignmentID, ProofUUID: proofUUID, TaskID: job.TaskID,
		WasmBinarySHA256: job.WasmBinarySHA256, OutputSHA256: outputSHA256,
		PayoutTransactionID: transactionID, PayoutINR: payout, ConsensusStatus: "VERIFIED",
		CreatedAt: createdAt,
	}
	if err := insertWalletTransaction(ctx, txA, transaction); err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	if _, err := txA.ExecContext(ctx, `
		INSERT INTO sandbox_status_audits (
			user_id, assignment_id, task_id, proof_uuid, wasm_binary_sha256,
			output_sha256, payout_txn_id, payout_amount_inr, consensus_status, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'VERIFIED', $9)`,
		userID, assignmentID, job.TaskID, proofUUID, job.WasmBinarySHA256,
		outputSHA256, transactionID, payout, createdAt); err != nil {
		if isUniqueViolation(err) {
			return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrJobAlreadyDone
		}
		return wallet.Transaction{}, archive.SandboxStatusLog{}, fmt.Errorf("save compute audit in Vault A: %w", err)
	}

	err = store.commitSplit(ctx, txA, func(txB *sql.Tx) error {
		_, err := txB.ExecContext(ctx, `
			INSERT INTO compute_execution_proofs (
				proof_uuid, task_id, wasm_binary_sha256, output_sha256, consensus_status, created_at
			) VALUES ($1, $2, $3, $4, 'VERIFIED', $5)`,
			proofUUID, job.TaskID, job.WasmBinarySHA256, outputSHA256, createdAt)
		return err
	})
	if err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	return transaction, logEntry, nil
}

func (store *Store) findComputeJob(ctx context.Context, taskID string) (compute.Job, error) {
	var job compute.Job
	err := store.vaultB.QueryRowContext(ctx, `
		SELECT task_id::text, job_type, title, description, benchmark_input,
			expected_output_sha256, wasm_binary_sha256, requires_charging,
			min_battery_pct, max_thermal_status, max_device_temp_c::float8,
			payout_inr::text, expires_at
		FROM compute_tasks WHERE task_id = $1`, strings.ToLower(taskID)).Scan(
		&job.TaskID, &job.JobType, &job.Title, &job.Description, &job.InputPayload,
		&job.ExpectedOutputSHA256, &job.WasmBinarySHA256, &job.RequiresCharging,
		&job.MinBatteryPct, &job.MaxThermalStatus, &job.MaxDeviceTempC,
		&job.PayoutINR, &job.ExpiresAt,
	)
	if err != nil {
		return compute.Job{}, err
	}
	job.PayoutPaise, err = amountPaise(job.PayoutINR)
	return job, err
}

func (store *Store) SubmitGeoProof(
	ctx context.Context,
	userID, assignmentID string,
	latitude, longitude float64,
	proof geo.ProofRecord,
) (wallet.Transaction, archive.GeoProofAudit, error) {
	mission, err := store.FindMission(ctx, proof.MissionID)
	if err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	if !mission.ExpiresAt.After(proof.CreatedAt) || mission.RadiusMeters < 1 ||
		mission.RadiusMeters > geo.MaxMissionRadiusM {
		return wallet.Transaction{}, archive.GeoProofAudit{}, geo.ErrMissionNotFound
	}
	if !validCoordinates(latitude, longitude) ||
		geo.DistanceMeters(mission.Latitude, mission.Longitude, latitude, longitude) > float64(mission.RadiusMeters) {
		return wallet.Transaction{}, archive.GeoProofAudit{}, geo.ErrOutsideGeofence
	}
	if !proof.PIIBlurred || !isSHA256(proof.ImageSHA256) || !isSHA256(proof.ProofSHA256) || !ids.IsUUID(proof.ProofUUID) {
		return wallet.Transaction{}, archive.GeoProofAudit{}, errors.New("geo proof record is invalid")
	}
	if mission.PayoutPaise < geo.MinPayoutPaise || mission.PayoutPaise > geo.MaxPayoutPaise {
		return wallet.Transaction{}, archive.GeoProofAudit{}, errors.New("geo mission payout is outside the configured range")
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	txA, err := store.vaultA.BeginTx(ctx, nil)
	if err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	defer txA.Rollback()
	if err := lockUser(ctx, txA, userID); err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	if err := requireAssignment(ctx, txA, userID, assignmentID, geo.ErrAssignmentNotFound); err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	var alreadyFiled bool
	if err := txA.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM geo_submission_audits
			WHERE assignment_id = $1 OR (user_id = $2 AND mission_id = $3)
		)`, assignmentID, userID, proof.MissionID).Scan(&alreadyFiled); err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	if alreadyFiled {
		return wallet.Transaction{}, archive.GeoProofAudit{}, geo.ErrMissionAlreadyFiled
	}
	if err := ensureWalletCreditCapacity(ctx, txA, userID, mission.PayoutPaise); err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}

	payout := wallet.FormatINR(mission.PayoutPaise)
	transaction := wallet.Transaction{
		ID: transactionID, UserID: userID, EngineSource: "GEO",
		AmountINR: payout, AmountPaise: mission.PayoutPaise, Status: "CLEARED",
		CreatedAt: proof.CreatedAt.UTC(),
		Entries:   []wallet.Entry{debitEntry("GEO", mission.PayoutPaise), creditEntry(userID, mission.PayoutPaise)},
	}
	audit := archive.GeoProofAudit{
		UserID: userID, AssignmentID: assignmentID, MissionID: mission.MissionID,
		ProofUUID: proof.ProofUUID, ImageSHA256: strings.ToLower(proof.ImageSHA256),
		ProofSHA256: strings.ToLower(proof.ProofSHA256), PayoutTransactionID: transactionID,
		PayoutINR: payout, SubmittedAt: proof.CreatedAt.UTC(),
	}
	if err := insertWalletTransaction(ctx, txA, transaction); err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	if _, err := txA.ExecContext(ctx, `
		INSERT INTO geo_submission_audits (
			user_id, assignment_id, mission_id, proof_uuid, image_sha256, proof_sha256,
			payout_txn_id, payout_amount_inr, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		userID, assignmentID, mission.MissionID, proof.ProofUUID, audit.ImageSHA256,
		audit.ProofSHA256, transactionID, payout, audit.SubmittedAt); err != nil {
		if isUniqueViolation(err) {
			return wallet.Transaction{}, archive.GeoProofAudit{}, geo.ErrMissionAlreadyFiled
		}
		return wallet.Transaction{}, archive.GeoProofAudit{}, fmt.Errorf("save geo audit in Vault A: %w", err)
	}

	err = store.commitSplit(ctx, txA, func(txB *sql.Tx) error {
		// Client GPS coordinates and contributor identity never enter Vault B.
		_, err := txB.ExecContext(ctx, `
			INSERT INTO geo_verification_proofs (
				proof_uuid, mission_id, image_sha256, proof_sha256, pii_blurred, created_at
			) VALUES ($1, $2, $3, $4, TRUE, $5)`,
			proof.ProofUUID, mission.MissionID, audit.ImageSHA256, audit.ProofSHA256, proof.CreatedAt.UTC())
		return err
	})
	if err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	return transaction, audit, nil
}

func (store *Store) ListFeed(ctx context.Context, userID string) (archive.Feed, error) {
	feed := archive.Feed{
		UserID: userID, IPAssignments: make([]legal.Receipt, 0),
		VoiceSubmissions:  make([]voice.SubmissionAudit, 0),
		GeoProofs:         make([]archive.GeoProofAudit, 0),
		SandboxStatusLogs: make([]archive.SandboxStatusLog, 0),
	}
	receiptRows, err := store.vaultA.QueryContext(ctx, receiptSelect+`
		WHERE user_id = $1 ORDER BY created_at DESC`, strings.ToLower(userID))
	if err != nil {
		return archive.Feed{}, fmt.Errorf("list IP assignments from Vault A: %w", err)
	}
	for receiptRows.Next() {
		receipt, err := scanReceipt(receiptRows)
		if err != nil {
			receiptRows.Close()
			return archive.Feed{}, err
		}
		feed.IPAssignments = append(feed.IPAssignments, receipt)
	}
	if err := receiptRows.Err(); err != nil {
		receiptRows.Close()
		return archive.Feed{}, err
	}
	if err := receiptRows.Close(); err != nil {
		return archive.Feed{}, err
	}

	voiceRows, err := store.vaultA.QueryContext(ctx, `
		SELECT user_id::text, assignment_id::text, clip_uuid::text, audio_sha256,
			audit_sha256, payout_txn_id::text, payout_amount_inr::text, created_at
		FROM voice_submission_audits WHERE user_id = $1 ORDER BY created_at DESC`, strings.ToLower(userID))
	if err != nil {
		return archive.Feed{}, fmt.Errorf("list voice audits from Vault A: %w", err)
	}
	for voiceRows.Next() {
		var audit voice.SubmissionAudit
		if err := voiceRows.Scan(
			&audit.UserID, &audit.AssignmentID, &audit.ClipUUID, &audit.AudioSHA256,
			&audit.AuditSHA256, &audit.PayoutTransactionID, &audit.PayoutINR, &audit.SubmittedAt,
		); err != nil {
			voiceRows.Close()
			return archive.Feed{}, err
		}
		feed.VoiceSubmissions = append(feed.VoiceSubmissions, audit)
	}
	if err := voiceRows.Err(); err != nil {
		voiceRows.Close()
		return archive.Feed{}, err
	}
	if err := voiceRows.Close(); err != nil {
		return archive.Feed{}, err
	}

	geoRows, err := store.vaultA.QueryContext(ctx, `
		SELECT user_id::text, assignment_id::text, mission_id::text, proof_uuid::text,
			image_sha256, proof_sha256, payout_txn_id::text, payout_amount_inr::text, created_at
		FROM geo_submission_audits WHERE user_id = $1 ORDER BY created_at DESC`, strings.ToLower(userID))
	if err != nil {
		return archive.Feed{}, fmt.Errorf("list geo audits from Vault A: %w", err)
	}
	for geoRows.Next() {
		var audit archive.GeoProofAudit
		if err := geoRows.Scan(
			&audit.UserID, &audit.AssignmentID, &audit.MissionID, &audit.ProofUUID,
			&audit.ImageSHA256, &audit.ProofSHA256, &audit.PayoutTransactionID,
			&audit.PayoutINR, &audit.SubmittedAt,
		); err != nil {
			geoRows.Close()
			return archive.Feed{}, err
		}
		feed.GeoProofs = append(feed.GeoProofs, audit)
	}
	if err := geoRows.Err(); err != nil {
		geoRows.Close()
		return archive.Feed{}, err
	}
	if err := geoRows.Close(); err != nil {
		return archive.Feed{}, err
	}

	sandboxRows, err := store.vaultA.QueryContext(ctx, `
		SELECT user_id::text, assignment_id::text, proof_uuid::text, task_id::text,
			wasm_binary_sha256, output_sha256, payout_txn_id::text,
			payout_amount_inr::text, consensus_status, created_at
		FROM sandbox_status_audits WHERE user_id = $1 ORDER BY created_at DESC`, strings.ToLower(userID))
	if err != nil {
		return archive.Feed{}, fmt.Errorf("list compute audits from Vault A: %w", err)
	}
	for sandboxRows.Next() {
		var logEntry archive.SandboxStatusLog
		if err := sandboxRows.Scan(
			&logEntry.UserID, &logEntry.AssignmentID, &logEntry.ProofUUID, &logEntry.TaskID,
			&logEntry.WasmBinarySHA256, &logEntry.OutputSHA256, &logEntry.PayoutTransactionID,
			&logEntry.PayoutINR, &logEntry.ConsensusStatus, &logEntry.CreatedAt,
		); err != nil {
			sandboxRows.Close()
			return archive.Feed{}, err
		}
		feed.SandboxStatusLogs = append(feed.SandboxStatusLogs, logEntry)
	}
	if err := sandboxRows.Err(); err != nil {
		sandboxRows.Close()
		return archive.Feed{}, err
	}
	if err := sandboxRows.Close(); err != nil {
		return archive.Feed{}, err
	}
	sort.Slice(feed.SandboxStatusLogs, func(i, j int) bool {
		return feed.SandboxStatusLogs[i].CreatedAt.After(feed.SandboxStatusLogs[j].CreatedAt)
	})
	return feed, nil
}

func (store *Store) Credit(ctx context.Context, userID, engineSource string, amountPaise int64, createdAt time.Time) (wallet.Transaction, error) {
	if amountPaise <= 0 || amountPaise > 9999999999 {
		return wallet.Transaction{}, errors.New("credit amount is outside the supported range")
	}
	if engineSource != "GEO" && engineSource != "VOICE" && engineSource != "COMPUTE" {
		return wallet.Transaction{}, errors.New("unsupported wallet credit source")
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, err
	}
	transaction := wallet.Transaction{
		ID: transactionID, UserID: userID, EngineSource: engineSource,
		AmountINR: wallet.FormatINR(amountPaise), AmountPaise: amountPaise,
		Status: "CLEARED", CreatedAt: createdAt.UTC(),
		Entries: []wallet.Entry{debitEntry(engineSource, amountPaise), creditEntry(userID, amountPaise)},
	}
	tx, err := store.vaultA.BeginTx(ctx, nil)
	if err != nil {
		return wallet.Transaction{}, err
	}
	defer tx.Rollback()
	if err := lockUser(ctx, tx, userID); err != nil {
		return wallet.Transaction{}, err
	}
	if err := ensureWalletCreditCapacity(ctx, tx, userID, amountPaise); err != nil {
		return wallet.Transaction{}, err
	}
	if err := insertWalletTransaction(ctx, tx, transaction); err != nil {
		return wallet.Transaction{}, err
	}
	if err := tx.Commit(); err != nil {
		return wallet.Transaction{}, fmt.Errorf("commit wallet credit: %w", err)
	}
	return transaction, nil
}

func (store *Store) RequestPayout(
	ctx context.Context,
	userID string,
	amountPaise int64,
	upiID, status string,
	createdAt time.Time,
) (wallet.PayoutReceipt, error) {
	if amountPaise < wallet.MinimumPayoutPaise || amountPaise > 9999999999 {
		return wallet.PayoutReceipt{}, errors.New("payout must meet the INR 5.00 minimum and supported maximum")
	}
	if status != "PROCESSING" && status != "CLEARED" {
		return wallet.PayoutReceipt{}, errors.New("payout status must be PROCESSING or CLEARED")
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.PayoutReceipt{}, err
	}
	encryptedVPA, err := store.encryptUPIVPA(upiID)
	if err != nil {
		return wallet.PayoutReceipt{}, err
	}
	createdAt = createdAt.UTC()
	utrReference := ""
	if status == "CLEARED" {
		utrReference = "MOCK-" + strings.ReplaceAll(transactionID, "-", "")
	}
	payout := wallet.FormatINR(amountPaise)
	transaction := wallet.Transaction{
		ID: transactionID, UserID: userID, EngineSource: "PAYOUT", AmountINR: payout,
		AmountPaise: amountPaise, Status: status, CreatedAt: createdAt,
		UTRReference: utrReference, UPIIDMasked: wallet.MaskUPIID(upiID),
		UPIEncrypted: encryptedVPA,
		Entries: []wallet.Entry{
			{Account: "USER:" + userID, Direction: "DEBIT", AmountINR: payout, AmountPaise: amountPaise},
			{Account: "CLEARING:UPI_PAYOUT", Direction: "CREDIT", AmountINR: payout, AmountPaise: amountPaise},
		},
	}
	tx, err := store.vaultA.BeginTx(ctx, nil)
	if err != nil {
		return wallet.PayoutReceipt{}, err
	}
	defer tx.Rollback()
	if err := lockUser(ctx, tx, userID); err != nil {
		return wallet.PayoutReceipt{}, err
	}
	balance, err := walletBalance(ctx, tx, userID)
	if err != nil {
		return wallet.PayoutReceipt{}, err
	}
	if balance < amountPaise {
		return wallet.PayoutReceipt{}, wallet.ErrInsufficientFunds
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET upi_vpa_encrypted = $2 WHERE user_id = $1`, userID, encryptedVPA); err != nil {
		return wallet.PayoutReceipt{}, fmt.Errorf("store encrypted UPI VPA in Vault A: %w", err)
	}
	if err := insertWalletTransaction(ctx, tx, transaction); err != nil {
		return wallet.PayoutReceipt{}, err
	}
	remainingBalance, err := walletBalance(ctx, tx, userID)
	if err != nil {
		return wallet.PayoutReceipt{}, fmt.Errorf("read remaining wallet balance in Vault A: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return wallet.PayoutReceipt{}, fmt.Errorf("commit wallet payout: %w", err)
	}
	return wallet.PayoutReceipt{
		PayoutID: transaction.ID, UTRReference: transaction.UTRReference,
		Status: transaction.Status, AmountINR: transaction.AmountINR,
		AmountPaise: transaction.AmountPaise, UPIIDMasked: transaction.UPIIDMasked,
		RemainingBalanceINR: wallet.FormatINR(remainingBalance), CreatedAt: transaction.CreatedAt,
	}, nil
}

func (store *Store) ListLedger(ctx context.Context, userID string) ([]wallet.Transaction, error) {
	rows, err := store.vaultA.QueryContext(ctx, `
		SELECT l.txn_id::text, l.user_id::text, l.engine_source, l.amount_inr::text,
			(l.amount_inr * 100)::bigint, l.status, l.created_at,
			l.upi_utr_reference, l.upi_id_masked,
			j.account_code, j.entry_side, (j.amount_inr * 100)::bigint
		FROM wallet_ledger l
		LEFT JOIN wallet_journal_entries j ON j.txn_id = l.txn_id
		WHERE l.user_id = $1
		ORDER BY l.created_at, l.txn_id, j.entry_id`, strings.ToLower(userID))
	if err != nil {
		return nil, fmt.Errorf("list wallet ledger from Vault A: %w", err)
	}
	defer rows.Close()
	transactions := make([]wallet.Transaction, 0)
	indices := make(map[string]int)
	for rows.Next() {
		var id, user, engine, amount, status string
		var amountPaise int64
		var createdAt time.Time
		var utrReference, upiIDMasked sql.NullString
		var account, direction sql.NullString
		var entryPaise sql.NullInt64
		if err := rows.Scan(
			&id, &user, &engine, &amount, &amountPaise, &status, &createdAt,
			&utrReference, &upiIDMasked,
			&account, &direction, &entryPaise,
		); err != nil {
			return nil, err
		}
		index, exists := indices[id]
		if !exists {
			index = len(transactions)
			indices[id] = index
			transactions = append(transactions, wallet.Transaction{
				ID: id, UserID: user, EngineSource: engine, AmountINR: amount,
				AmountPaise: amountPaise, Status: status, CreatedAt: createdAt,
				UTRReference: utrReference.String, UPIIDMasked: upiIDMasked.String,
				Entries: make([]wallet.Entry, 0, 2),
			})
		}
		if account.Valid {
			transactions[index].Entries = append(transactions[index].Entries, wallet.Entry{
				Account: account.String, Direction: direction.String,
				AmountINR: wallet.FormatINR(entryPaise.Int64), AmountPaise: entryPaise.Int64,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return transactions, nil
}

func lockUser(ctx context.Context, tx *sql.Tx, userID string) error {
	var lockedID string
	err := tx.QueryRowContext(ctx, `SELECT user_id::text FROM users WHERE user_id = $1 FOR UPDATE`, strings.ToLower(userID)).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("wallet user was not found in Vault A")
	}
	if err != nil {
		return fmt.Errorf("lock Vault A user row: %w", err)
	}
	return nil
}

func requireAssignment(ctx context.Context, tx *sql.Tx, userID, assignmentID string, missingErr error) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM ip_assignments WHERE assignment_id = $1 AND user_id = $2
		)`, strings.ToLower(assignmentID), strings.ToLower(userID)).Scan(&exists); err != nil {
		return fmt.Errorf("verify signed assignment in Vault A: %w", err)
	}
	if !exists {
		return missingErr
	}
	return nil
}

func insertWalletTransaction(ctx context.Context, tx *sql.Tx, transaction wallet.Transaction) error {
	if len(transaction.Entries) != 2 ||
		transaction.Entries[0].AmountPaise != transaction.Entries[1].AmountPaise ||
		transaction.Entries[0].AmountPaise <= 0 ||
		transaction.Entries[0].Direction == transaction.Entries[1].Direction {
		return errors.New("wallet journal entries are not balanced")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO wallet_ledger (
			txn_id, user_id, engine_source, amount_inr, status, upi_utr_reference,
			upi_id_encrypted, upi_id_masked, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		transaction.ID, transaction.UserID, transaction.EngineSource,
		transaction.AmountINR, transaction.Status, nullableString(transaction.UTRReference),
		nullableBytes(transaction.UPIEncrypted), nullableString(transaction.UPIIDMasked),
		transaction.CreatedAt.UTC()); err != nil {
		return fmt.Errorf("insert wallet transaction: %w", err)
	}
	for _, entry := range transaction.Entries {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO wallet_journal_entries (txn_id, account_code, entry_side, amount_inr, created_at)
			VALUES ($1, $2, $3, $4, $5)`,
			transaction.ID, entry.Account, entry.Direction, entry.AmountINR, transaction.CreatedAt.UTC()); err != nil {
			return fmt.Errorf("insert wallet journal entry: %w", err)
		}
	}
	return nil
}

func walletBalance(ctx context.Context, tx *sql.Tx, userID string) (int64, error) {
	var balance int64
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(
			CASE
				WHEN j.account_code = 'USER:' || $1 AND j.entry_side = 'CREDIT'
					AND l.status = 'CLEARED' THEN j.amount_inr * 100
				WHEN j.account_code = 'USER:' || $1 AND j.entry_side = 'DEBIT'
					AND l.engine_source = 'PAYOUT'
					AND l.status IN ('PENDING', 'PROCESSING', 'CLEARED', 'PAID')
					THEN -j.amount_inr * 100
				ELSE 0
			END
		), 0)::bigint
		FROM wallet_journal_entries j
		JOIN wallet_ledger l ON l.txn_id = j.txn_id`, strings.ToLower(userID)).Scan(&balance)
	return balance, err
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullableBytes(value []byte) any {
	if len(value) == 0 {
		return nil
	}
	return value
}

func ensureWalletCreditCapacity(ctx context.Context, tx *sql.Tx, userID string, amountPaise int64) error {
	balance, err := walletBalance(ctx, tx, userID)
	if err != nil {
		return fmt.Errorf("read wallet balance in Vault A: %w", err)
	}
	if balance > math.MaxInt64-amountPaise {
		return errors.New("wallet balance overflow")
	}
	return nil
}

func debitEntry(engineSource string, amountPaise int64) wallet.Entry {
	amount := wallet.FormatINR(amountPaise)
	return wallet.Entry{Account: "CLEARING:" + engineSource, Direction: "DEBIT", AmountINR: amount, AmountPaise: amountPaise}
}

func creditEntry(userID string, amountPaise int64) wallet.Entry {
	amount := wallet.FormatINR(amountPaise)
	return wallet.Entry{Account: "USER:" + userID, Direction: "CREDIT", AmountINR: amount, AmountPaise: amountPaise}
}

func (store *Store) encryptUPIVPA(vpa string) ([]byte, error) {
	block, err := aes.NewCipher(store.encryptionKey)
	if err != nil {
		return nil, fmt.Errorf("create UPI encryptor: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create UPI encryptor: %w", err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate UPI encryption nonce: %w", err)
	}
	return append(nonce, aead.Seal(nil, nonce, []byte(vpa), nil)...), nil
}

func (store *Store) commitSplit(ctx context.Context, txA *sql.Tx, writeVaultB func(*sql.Tx) error) error {
	txB, err := store.vaultB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin Vault B transaction: %w", err)
	}
	defer txB.Rollback()
	if err := writeVaultB(txB); err != nil {
		return fmt.Errorf("write anonymous record in Vault B: %w", err)
	}
	if err := txB.Commit(); err != nil {
		return fmt.Errorf("commit anonymous record in Vault B: %w", err)
	}
	// Commit Vault B first: a later Vault A failure can leave only an unlinked, anonymous proof, never a paid audit without its proof.
	if err := txA.Commit(); err != nil {
		return fmt.Errorf("commit identity and wallet records in Vault A: %w", err)
	}
	return nil
}

func (store *Store) seedCommercialData(ctx context.Context) error {
	tx, err := store.vaultB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, mission := range geo.DefaultMissions() {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO geo_missions (
				mission_id, b2b_client_id, category, title, description,
				target_location, radius_meters, payout_inr, expires_at
			) VALUES ($1, $2, $3, $4, $5, ST_SetSRID(ST_MakePoint($6, $7), 4326)::geography, $8, $9, $10)
			ON CONFLICT (mission_id) DO NOTHING`,
			mission.MissionID, "00000000-0000-4000-8000-000000000001",
			mission.Category, mission.Title, mission.Description,
			mission.Longitude, mission.Latitude, mission.RadiusMeters,
			mission.PayoutINR, mission.ExpiresAt.UTC())
		if err != nil {
			return fmt.Errorf("seed geo mission: %w", err)
		}
	}
	for _, job := range compute.DefaultJobs() {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO compute_tasks (
				task_id, b2b_job_id, job_type, title, description, benchmark_input,
				expected_output_sha256, payout_inr, requires_charging, min_battery_pct,
				max_thermal_status, max_device_temp_c, wasm_binary_sha256,
				ed25519_task_signature, input_shard_uri, consensus_status, expires_at
			) VALUES ($1, $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12,
				'LOCAL_DEVELOPMENT_BENCHMARK', $13, 'QUEUED', $14)
			ON CONFLICT (task_id) DO NOTHING`,
			job.TaskID, job.JobType, job.Title, job.Description, job.InputPayload,
			job.ExpectedOutputSHA256, job.PayoutINR, job.RequiresCharging,
			job.MinBatteryPct, job.MaxThermalStatus, job.MaxDeviceTempC,
			job.WasmBinarySHA256, "inline://benchmark/"+job.TaskID, job.ExpiresAt.UTC())
		if err != nil {
			return fmt.Errorf("seed compute job: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit Vault B catalog seed: %w", err)
	}
	return nil
}

func amountPaise(amount string) (int64, error) {
	parts := strings.SplitN(amount, ".", 2)
	if len(parts) != 2 || len(parts[1]) != 2 {
		return 0, fmt.Errorf("invalid INR amount %q", amount)
	}
	rupees, err := parseInt64(parts[0])
	if err != nil {
		return 0, err
	}
	paise, err := parseInt64(parts[1])
	if err != nil {
		return 0, err
	}
	return rupees*100 + paise, nil
}

func parseInt64(value string) (int64, error) {
	return strconv.ParseInt(value, 10, 64)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func validCoordinates(latitude, longitude float64) bool {
	return !math.IsNaN(latitude) && !math.IsInf(latitude, 0) &&
		!math.IsNaN(longitude) && !math.IsInf(longitude, 0) &&
		latitude >= -90 && latitude <= 90 && longitude >= -180 && longitude <= 180
}

var (
	_ auth.Repository    = (*Store)(nil)
	_ legal.Repository   = (*Store)(nil)
	_ voice.Repository   = (*Store)(nil)
	_ geo.Repository     = (*Store)(nil)
	_ compute.Repository = (*Store)(nil)
	_ archive.Repository = (*Store)(nil)
	_ wallet.Repository  = (*Store)(nil)
)
