package archive

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/legal"
	"github.com/tattvashila-labs/traksha-backend/internal/voice"
)

type SandboxStatusLog struct {
	UserID              string    `json:"-"`
	AssignmentID        string    `json:"assignment_id"`
	ProofUUID           string    `json:"proof_uuid"`
	TaskID              string    `json:"task_id"`
	WasmBinarySHA256    string    `json:"wasm_binary_sha256"`
	OutputSHA256        string    `json:"output_sha256"`
	PayoutTransactionID string    `json:"payout_txn_id"`
	PayoutINR           string    `json:"payout_inr"`
	ConsensusStatus     string    `json:"consensus_status"`
	CreatedAt           time.Time `json:"created_at"`
}

type GeoProofAudit struct {
	UserID              string    `json:"-"`
	AssignmentID        string    `json:"assignment_id"`
	MissionID           string    `json:"mission_id"`
	ProofUUID           string    `json:"proof_uuid"`
	ImageSHA256         string    `json:"image_sha256"`
	ProofSHA256         string    `json:"proof_sha256"`
	PayoutTransactionID string    `json:"payout_txn_id"`
	PayoutINR           string    `json:"payout_inr"`
	SubmittedAt         time.Time `json:"submitted_at"`
}

type Feed struct {
	UserID            string                  `json:"user_id"`
	IPAssignments     []legal.Receipt         `json:"ip_assignments"`
	VoiceSubmissions  []voice.SubmissionAudit `json:"voice_submissions"`
	GeoProofs         []GeoProofAudit         `json:"geo_proofs"`
	SandboxStatusLogs []SandboxStatusLog      `json:"sandbox_status_logs"`
}

type Repository interface {
	ListFeed(ctx context.Context, userID string) (Feed, error)
}

type Handler struct {
	repository Repository
	sessions   auth.SessionVerifier
}

func NewHandler(repository Repository, sessions auth.SessionVerifier) *Handler {
	return &Handler{repository: repository, sessions: sessions}
}

func (handler *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/archive/feed", handler.getFeed)
}

func (handler *Handler) getFeed(w http.ResponseWriter, r *http.Request) {
	session, err := handler.sessions.Verify(auth.BearerToken(r))
	if err != nil {
		auth.WriteError(w, http.StatusUnauthorized, "unauthorized", "a valid session token is required")
		return
	}
	feed, err := handler.repository.ListFeed(r.Context(), session.UserID)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			auth.WriteError(w, http.StatusRequestTimeout, "request_cancelled", "archive feed request was cancelled")
			return
		}
		auth.WriteError(w, http.StatusInternalServerError, "archive_error", "could not retrieve archive feed")
		return
	}
	feed.UserID = session.UserID
	auth.WriteJSON(w, http.StatusOK, feed)
}
