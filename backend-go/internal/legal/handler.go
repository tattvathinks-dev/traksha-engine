package legal

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
)

const AgreementVersion = "TRAKSHA-IP-v1.0-IN"

type Receipt struct {
	AssignmentID           string    `json:"assignment_id"`
	UserID                 string    `json:"user_id"`
	CommercialItemUUID     string    `json:"commercial_item_uuid"`
	AgreementVersion       string    `json:"agreement_version"`
	OTPVerifiedAt          time.Time `json:"otp_verified_at"`
	ClientIP               string    `json:"client_ip"`
	PlayIntegrityTokenHash string    `json:"play_integrity_token_hash"`
	ConsentVoiceprintURI   string    `json:"consent_voiceprint_uri"`
	SignedContractSHA256   string    `json:"signed_contract_sha256"`
	CreatedAt              time.Time `json:"created_at"`
}

type Repository interface {
	SaveReceipt(ctx context.Context, receipt Receipt) error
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
	mux.HandleFunc("POST /v1/legal/ip-assignment/sign", handler.signAssignment)
}

func (handler *Handler) signAssignment(w http.ResponseWriter, r *http.Request) {
	var request struct {
		UserID                  string `json:"user_id"`
		CommercialItemUUID      string `json:"commercial_item_uuid"`
		ConsentVoiceprintBase64 string `json:"consent_voiceprint_base64"`
		PlayIntegrityToken      string `json:"play_integrity_token"`
	}
	if err := auth.DecodeJSON(w, r, &request); err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	session, err := handler.sessions.Verify(auth.BearerToken(r))
	if err != nil {
		auth.WriteError(w, http.StatusUnauthorized, "unauthorized", "a valid session token is required")
		return
	}
	if !ids.IsUUID(request.UserID) || !strings.EqualFold(request.UserID, session.UserID) || !ids.IsUUID(request.CommercialItemUUID) {
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", "user_id must match the session and commercial_item_uuid must be a UUID")
		return
	}
	if len(request.PlayIntegrityToken) == 0 || len(request.PlayIntegrityToken) > 8192 {
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", "play_integrity_token is required")
		return
	}
	if len(request.ConsentVoiceprintBase64) == 0 || len(request.ConsentVoiceprintBase64) > 350000 {
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", "consent_voiceprint_base64 is required")
		return
	}
	voiceprint, err := base64.StdEncoding.DecodeString(request.ConsentVoiceprintBase64)
	if err != nil || len(voiceprint) == 0 {
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", "consent_voiceprint_base64 must contain valid non-empty base64 data")
		return
	}

	clientIP, err := remoteClientIP(r.RemoteAddr)
	if err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_client_ip", "could not determine client IP")
		return
	}
	createdAt := handler.now().UTC()
	timestamp := createdAt.Format(time.RFC3339Nano)
	signingInput := strings.Join([]string{
		strings.ToLower(request.UserID),
		strings.ToLower(request.CommercialItemUUID),
		AgreementVersion,
		timestamp,
		clientIP,
	}, "|")
	receiptHash := sha256.Sum256([]byte(signingInput))
	integrityHash := sha256.Sum256([]byte(request.PlayIntegrityToken))
	voiceprintHash := sha256.Sum256(voiceprint)
	assignmentID, err := ids.NewUUID()
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "receipt_error", "could not create legal receipt")
		return
	}

	receipt := Receipt{
		AssignmentID:           assignmentID,
		UserID:                 strings.ToLower(request.UserID),
		CommercialItemUUID:     strings.ToLower(request.CommercialItemUUID),
		AgreementVersion:       AgreementVersion,
		OTPVerifiedAt:          session.OTPVerifiedAt,
		ClientIP:               clientIP,
		PlayIntegrityTokenHash: hex.EncodeToString(integrityHash[:]),
		ConsentVoiceprintURI:   "pending://vault-a/voiceprints/sha256/" + hex.EncodeToString(voiceprintHash[:]),
		SignedContractSHA256:   hex.EncodeToString(receiptHash[:]),
		CreatedAt:              createdAt,
	}
	if err := handler.repository.SaveReceipt(r.Context(), receipt); err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "receipt_store_error", "could not save legal receipt")
		return
	}
	auth.WriteJSON(w, http.StatusCreated, receipt)
}

func remoteClientIP(remoteAddress string) (string, error) {
	host, _, err := net.SplitHostPort(remoteAddress)
	if err != nil {
		return "", errors.New("invalid remote address")
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return "", errors.New("invalid remote IP")
	}
	return ip.String(), nil
}
