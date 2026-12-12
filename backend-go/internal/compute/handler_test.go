package compute_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/compute"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/legal"
	"github.com/tattvashila-labs/traksha-backend/internal/memory"
)

func TestSubmitComputeJobVerifiesBenchmarkCreditsWalletAndArchivesLog(t *testing.T) {
	server, store, userID, assignmentID, token := newComputeServer(t)
	job := compute.DefaultJobs()[0]
	response := submitJob(server, token, makeSubmitBody(t, assignmentID, job, job.ExpectedOutputSHA256, true, 80))
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	var result compute.SubmitResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "VERIFIED" || result.ProofUUID == "" ||
		result.OutputSHA256 != job.ExpectedOutputSHA256 ||
		result.WasmBinarySHA256 != job.WasmBinarySHA256 ||
		result.Payout.EngineSource != "COMPUTE" || result.Payout.AmountPaise != 500 {
		t.Fatalf("unexpected compute submission response: %+v", result)
	}
	if store.WalletBalance(userID) != 500 {
		t.Fatalf("wallet balance = %d, want 500", store.WalletBalance(userID))
	}
	if err := store.ValidateJournal(); err != nil {
		t.Fatalf("wallet journal is unbalanced: %v", err)
	}

	feed, err := store.ListFeed(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.SandboxStatusLogs) != 1 {
		t.Fatalf("sandbox archive entries = %d, want 1", len(feed.SandboxStatusLogs))
	}
	logEntry := feed.SandboxStatusLogs[0]
	if logEntry.TaskID != job.TaskID || logEntry.AssignmentID != assignmentID ||
		logEntry.ProofUUID != result.ProofUUID || logEntry.OutputSHA256 != job.ExpectedOutputSHA256 ||
		logEntry.ConsensusStatus != "VERIFIED" || logEntry.PayoutINR != "5.00" {
		t.Fatalf("archive log does not match verified job: %+v", logEntry)
	}

	replay := submitJob(server, token, makeSubmitBody(t, assignmentID, job, job.ExpectedOutputSHA256, true, 80))
	if replay.Code != http.StatusConflict || store.WalletBalance(userID) != 500 {
		t.Fatalf("replayed job status=%d balance=%d", replay.Code, store.WalletBalance(userID))
	}

	available := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/compute/jobs/available", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	server.ServeHTTP(available, request)
	var remaining struct {
		Jobs []compute.Job `json:"jobs"`
	}
	if err := json.Unmarshal(available.Body.Bytes(), &remaining); err != nil {
		t.Fatal(err)
	}
	if len(remaining.Jobs) != 1 || remaining.Jobs[0].TaskID == job.TaskID {
		t.Fatalf("completed job was not removed from available list: %+v", remaining.Jobs)
	}
}

func TestSubmitComputeJobRejectsBenchmarkMismatchAndUnsafeDevice(t *testing.T) {
	tests := []struct {
		name       string
		outputHash string
		isCharging bool
		batteryPct int
		wantStatus int
	}{
		{name: "wrong benchmark", outputHash: strings.Repeat("f", 64), isCharging: true, batteryPct: 80, wantStatus: http.StatusUnprocessableEntity},
		{name: "not charging", outputHash: "", isCharging: false, batteryPct: 80, wantStatus: http.StatusUnprocessableEntity},
		{name: "battery below threshold", outputHash: "", isCharging: true, batteryPct: 39, wantStatus: http.StatusUnprocessableEntity},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server, store, userID, assignmentID, token := newComputeServer(t)
			job := compute.DefaultJobs()[0]
			outputHash := test.outputHash
			if outputHash == "" {
				outputHash = job.ExpectedOutputSHA256
			}
			response := submitJob(
				server,
				token,
				makeSubmitBody(t, assignmentID, job, outputHash, test.isCharging, test.batteryPct),
			)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			if store.WalletBalance(userID) != 0 {
				t.Fatal("rejected compute job changed the wallet balance")
			}
			feed, err := store.ListFeed(context.Background(), userID)
			if err != nil {
				t.Fatal(err)
			}
			if len(feed.SandboxStatusLogs) != 0 {
				t.Fatal("rejected compute job was appended to the archive")
			}
		})
	}
}

func TestAvailableComputeJobsRequireAuthenticationAndExposeSafePayouts(t *testing.T) {
	server, _, _, _, token := newComputeServer(t)
	unauthorized := httptest.NewRecorder()
	server.ServeHTTP(
		unauthorized,
		httptest.NewRequest(http.MethodGet, "/v1/compute/jobs/available", nil),
	)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized job list status = %d", unauthorized.Code)
	}

	request := httptest.NewRequest(http.MethodGet, "/v1/compute/jobs/available", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("job list status = %d, body = %s", response.Code, response.Body.String())
	}
	var result struct {
		Jobs []compute.Job `json:"jobs"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Jobs) < 2 {
		t.Fatalf("expected deterministic compute jobs, got %d", len(result.Jobs))
	}
	for _, job := range result.Jobs {
		payout, err := strconv.ParseFloat(job.PayoutINR, 64)
		if err != nil {
			t.Fatalf("invalid payout amount: %+v", job)
		}
		if !job.RequiresCharging || job.MinBatteryPct < 40 ||
			job.MaxThermalStatus > 2 || job.MaxDeviceTempC > 40 ||
			payout < 5 || payout > 15 ||
			job.ExpectedOutputSHA256 == "" || job.WasmBinarySHA256 == "" {
			t.Fatalf("compute job violates safety or payout contract: %+v", job)
		}
	}
}

func newComputeServer(t *testing.T) (*http.ServeMux, *memory.Store, string, string, string) {
	t.Helper()
	now := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	store := memory.NewStore()
	user, err := store.FindOrCreateUser(
		context.Background(),
		strings.Repeat("1", 64),
		strings.Repeat("2", 64),
		now,
	)
	if err != nil {
		t.Fatal(err)
	}
	assignmentID, err := ids.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	itemID, err := ids.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveReceipt(context.Background(), legal.Receipt{
		AssignmentID:         assignmentID,
		UserID:               user.ID,
		CommercialItemUUID:   itemID,
		AgreementVersion:     legal.AgreementVersion,
		CreatedAt:            now,
		SignedContractSHA256: strings.Repeat("a", 64),
	}); err != nil {
		t.Fatal(err)
	}
	sessions, err := auth.NewSessionManager(bytes.Repeat([]byte{7}, 32), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := sessions.Issue(user.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	compute.NewHandler(store, sessions, func() time.Time { return now }).Register(mux)
	return mux, store, user.ID, assignmentID, token
}

func makeSubmitBody(
	t *testing.T,
	assignmentID string,
	job compute.Job,
	outputSHA256 string,
	isCharging bool,
	batteryPct int,
) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"assignment_id":  assignmentID,
		"task_id":        job.TaskID,
		"output_sha256":  outputSHA256,
		"is_charging":    isCharging,
		"battery_pct":    batteryPct,
		"thermal_status": 1,
		"device_temp_c":  35.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func submitJob(server *http.ServeMux, token string, body []byte) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/v1/compute/jobs/submit", bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	return response
}
