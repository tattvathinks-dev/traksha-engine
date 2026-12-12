package compute

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/archive"
	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/wallet"
)

const (
	MinBatteryPercent = 40
	MaxThermalStatus  = 2
	MaxDeviceTempC    = 40.0
	MinPayoutPaise    = 500
	MaxPayoutPaise    = 1500
)

var (
	ErrAssignmentNotFound = errors.New("signed assignment not found for user")
	ErrJobNotFound        = errors.New("compute job not found")
	ErrOutputMismatch     = errors.New("compute output did not match expected benchmark")
	ErrUnsafeDevice       = errors.New("device does not meet compute safety thresholds")
	ErrJobAlreadyDone     = errors.New("compute job already completed")
	hashPattern           = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
)

type Job struct {
	TaskID               string    `json:"task_id"`
	JobType              string    `json:"job_type"`
	Title                string    `json:"title"`
	Description          string    `json:"description"`
	InputPayload         string    `json:"input_payload"`
	ExpectedOutputSHA256 string    `json:"expected_output_sha256"`
	WasmBinarySHA256     string    `json:"wasm_binary_sha256"`
	RequiresCharging     bool      `json:"requires_charging"`
	MinBatteryPct        int       `json:"min_battery_pct"`
	MaxThermalStatus     int       `json:"max_thermal_status"`
	MaxDeviceTempC       float64   `json:"max_device_temp_c"`
	PayoutINR            string    `json:"payout_inr"`
	ExpiresAt            time.Time `json:"expires_at"`
	PayoutPaise          int64     `json:"-"`
}

type ProofRecord struct {
	ProofUUID        string    `json:"proof_uuid"`
	TaskID           string    `json:"task_id"`
	WasmBinarySHA256 string    `json:"wasm_binary_sha256"`
	OutputSHA256     string    `json:"output_sha256"`
	ConsensusStatus  string    `json:"consensus_status"`
	CreatedAt        time.Time `json:"created_at"`
}

type SubmitResponse struct {
	ProofUUID        string             `json:"proof_uuid"`
	TaskID           string             `json:"task_id"`
	Status           string             `json:"status"`
	OutputSHA256     string             `json:"output_sha256"`
	WasmBinarySHA256 string             `json:"wasm_binary_sha256"`
	CreatedAt        time.Time          `json:"created_at"`
	Payout           wallet.Transaction `json:"payout_transaction"`
}

type Repository interface {
	ListAvailableJobs(ctx context.Context, userID string) ([]Job, error)
	SubmitComputeJob(
		ctx context.Context,
		userID, assignmentID string,
		taskID, outputSHA256 string,
		isCharging bool,
		batteryPct, thermalStatus int,
		deviceTempC float64,
		createdAt time.Time,
	) (wallet.Transaction, archive.SandboxStatusLog, error)
}

type Handler struct {
	repository Repository
	sessions   auth.SessionVerifier
	now        func() time.Time
}

func NewHandler(repository Repository, sessions auth.SessionVerifier, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}
	return &Handler{repository: repository, sessions: sessions, now: now}
}

func (handler *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/compute/jobs/available", handler.available)
	mux.HandleFunc("POST /v1/compute/jobs/submit", handler.submit)
}

func (handler *Handler) available(w http.ResponseWriter, r *http.Request) {
	session, ok := handler.authenticate(w, r)
	if !ok {
		return
	}
	jobs, err := handler.repository.ListAvailableJobs(r.Context(), session.UserID)
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "compute_jobs_error", "could not retrieve available compute jobs")
		return
	}
	auth.WriteJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (handler *Handler) submit(w http.ResponseWriter, r *http.Request) {
	session, ok := handler.authenticate(w, r)
	if !ok {
		return
	}
	var request struct {
		AssignmentID  string   `json:"assignment_id"`
		TaskID        string   `json:"task_id"`
		OutputSHA256  string   `json:"output_sha256"`
		IsCharging    *bool    `json:"is_charging"`
		BatteryPct    *int     `json:"battery_pct"`
		ThermalStatus *int     `json:"thermal_status"`
		DeviceTempC   *float64 `json:"device_temp_c"`
	}
	if err := auth.DecodeJSON(w, r, &request); err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if !ids.IsUUID(request.AssignmentID) || !ids.IsUUID(request.TaskID) {
		auth.WriteError(w, http.StatusBadRequest, "invalid_ids", "assignment_id and task_id must be UUIDs")
		return
	}
	if !hashPattern.MatchString(request.OutputSHA256) {
		auth.WriteError(w, http.StatusBadRequest, "invalid_output_hash", "output_sha256 must be a 64-character SHA-256 hex digest")
		return
	}
	if request.IsCharging == nil || request.BatteryPct == nil ||
		request.ThermalStatus == nil || request.DeviceTempC == nil {
		auth.WriteError(w, http.StatusBadRequest, "missing_device_attestation", "charging, battery, thermal status, and device temperature attestations are required")
		return
	}
	if !*request.IsCharging || *request.BatteryPct < MinBatteryPercent ||
		*request.BatteryPct > 100 || *request.ThermalStatus < 0 ||
		*request.ThermalStatus > MaxThermalStatus ||
		math.IsNaN(*request.DeviceTempC) || math.IsInf(*request.DeviceTempC, 0) ||
		*request.DeviceTempC < 0 || *request.DeviceTempC > MaxDeviceTempC {
		auth.WriteError(w, http.StatusUnprocessableEntity, "unsafe_device_state", "compute requires charging, battery >= 40%, thermal status <= 2, and device temperature <= 40°C")
		return
	}
	transaction, logEntry, err := handler.repository.SubmitComputeJob(
		r.Context(),
		session.UserID,
		request.AssignmentID,
		request.TaskID,
		strings.ToLower(request.OutputSHA256),
		*request.IsCharging,
		*request.BatteryPct,
		*request.ThermalStatus,
		*request.DeviceTempC,
		handler.now().UTC(),
	)
	if err != nil {
		switch {
		case errors.Is(err, ErrAssignmentNotFound):
			auth.WriteError(w, http.StatusForbidden, "assignment_not_owned", "assignment_id must identify your signed IP assignment")
		case errors.Is(err, ErrJobNotFound):
			auth.WriteError(w, http.StatusNotFound, "job_not_found", "compute job is not available")
		case errors.Is(err, ErrOutputMismatch):
			auth.WriteError(w, http.StatusUnprocessableEntity, "benchmark_mismatch", "output hash does not match the deterministic benchmark")
		case errors.Is(err, ErrUnsafeDevice):
			auth.WriteError(w, http.StatusUnprocessableEntity, "unsafe_device_state", "device does not meet the compute safety thresholds")
		case errors.Is(err, ErrJobAlreadyDone):
			auth.WriteError(w, http.StatusConflict, "job_already_completed", "compute job was already completed for this account")
		default:
			auth.WriteError(w, http.StatusInternalServerError, "compute_submit_error", "could not save compute result and wallet credit")
		}
		return
	}
	auth.WriteJSON(w, http.StatusCreated, SubmitResponse{
		ProofUUID:        logEntry.ProofUUID,
		TaskID:           logEntry.TaskID,
		Status:           logEntry.ConsensusStatus,
		OutputSHA256:     logEntry.OutputSHA256,
		WasmBinarySHA256: logEntry.WasmBinarySHA256,
		CreatedAt:        logEntry.CreatedAt,
		Payout:           transaction,
	})
}

func (handler *Handler) authenticate(w http.ResponseWriter, r *http.Request) (auth.Session, bool) {
	session, err := handler.sessions.Verify(auth.BearerToken(r))
	if err != nil {
		auth.WriteError(w, http.StatusUnauthorized, "unauthorized", "a valid session token is required")
		return auth.Session{}, false
	}
	return session, true
}

func DefaultJobs() []Job {
	expiresAt := time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC)
	jobs := []Job{
		{
			TaskID:           "8a000001-4d4a-4a2d-9a5e-2b7c42f70001",
			JobType:          "REGIONAL_OCR_VERIFY",
			Title:            "Regional OCR verification",
			Description:      "Normalize and verify a short regional storefront index token.",
			InputPayload:     "raipur|durg|chhattisgarhi",
			RequiresCharging: true,
			MinBatteryPct:    MinBatteryPercent,
			MaxThermalStatus: MaxThermalStatus,
			MaxDeviceTempC:   MaxDeviceTempC,
			PayoutINR:        "5.00",
			PayoutPaise:      500,
			ExpiresAt:        expiresAt,
		},
		{
			TaskID:           "8a000002-4d4a-4a2d-9a5e-2b7c42f70002",
			JobType:          "PHONETIC_CHECKSUM_BATCH",
			Title:            "Phonetic checksum batch",
			Description:      "Compute the versioned checksum for a regional phonetic index batch.",
			InputPayload:     "traksha|raipur|market",
			RequiresCharging: true,
			MinBatteryPct:    MinBatteryPercent,
			MaxThermalStatus: MaxThermalStatus,
			MaxDeviceTempC:   MaxDeviceTempC,
			PayoutINR:        "15.00",
			PayoutPaise:      1500,
			ExpiresAt:        expiresAt,
		},
	}
	for index := range jobs {
		jobs[index].ExpectedOutputSHA256 = ExpectedOutputSHA256(jobs[index].JobType, jobs[index].InputPayload)
		jobs[index].WasmBinarySHA256 = kernelManifestSHA256(jobs[index].JobType)
	}
	return jobs
}

func ExpectedOutput(jobType, input string) (string, error) {
	normalized := strings.TrimSpace(input)
	switch jobType {
	case "REGIONAL_OCR_VERIFY":
		return "OCR_VERIFIED:" + strings.ToUpper(normalized), nil
	case "PHONETIC_CHECKSUM_BATCH":
		inputDigest := sha256.Sum256([]byte(strings.ToLower(normalized)))
		return "PHONETIC_SHA256:" + hex.EncodeToString(inputDigest[:]), nil
	default:
		return "", errors.New("unsupported deterministic compute job type")
	}
}

func ExpectedOutputSHA256(jobType, input string) string {
	output, err := ExpectedOutput(jobType, input)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256([]byte(output))
	return hex.EncodeToString(digest[:])
}

func ValidateDeviceState(isCharging bool, batteryPct, thermalStatus int, deviceTempC float64) bool {
	return isCharging && batteryPct >= MinBatteryPercent && batteryPct <= 100 &&
		thermalStatus >= 0 && thermalStatus <= MaxThermalStatus &&
		!math.IsNaN(deviceTempC) && !math.IsInf(deviceTempC, 0) &&
		deviceTempC >= 0 && deviceTempC <= MaxDeviceTempC
}

func ValidateOutput(job Job, outputSHA256 string) bool {
	return hashPattern.MatchString(outputSHA256) &&
		strings.EqualFold(job.ExpectedOutputSHA256, outputSHA256)
}

func SortJobs(jobs []Job) {
	sort.Slice(jobs, func(i, j int) bool {
		return jobs[i].TaskID < jobs[j].TaskID
	})
}

func kernelManifestSHA256(jobType string) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("traksha-allowlisted-compute-kernel-v1|%s", jobType)))
	return hex.EncodeToString(digest[:])
}
