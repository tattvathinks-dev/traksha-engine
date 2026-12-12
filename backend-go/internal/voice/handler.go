package voice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/legal"
	"github.com/tattvashila-labs/traksha-backend/internal/wallet"
)

const (
	MinClipDurationSeconds = 5.0
	MaxClipDurationSeconds = 60.0
	MinSNRDB               = 18.0
	MinAntiDeepfakeScore   = 0.85
	MaxAudioBytes          = 5 << 20
	maxRequestBytes        = 7 << 20
)

var (
	ErrAssignmentNotFound         = errors.New("signed assignment not found for user")
	ErrAlreadySubmitted           = errors.New("assignment already used for a voice submission")
	ErrQualityVerifierUnavailable = errors.New("trusted voice quality verifier is not configured")
	ErrQualityRejected            = errors.New("voice clip did not pass quality checks")
)

type Prompt struct {
	PromptID        string `json:"prompt_id"`
	LanguageDialect string `json:"language_dialect"`
	DomainCategory  string `json:"domain_category"`
	PromptText      string `json:"prompt_text"`
	PayoutINR       string `json:"payout_inr"`
	payoutPaise     int64
}

type ClipRecord struct {
	ClipUUID          string    `json:"clip_uuid"`
	PromptID          string    `json:"prompt_id"`
	LanguageDialect   string    `json:"language_dialect"`
	DomainCategory    string    `json:"domain_category"`
	DurationSeconds   float64   `json:"duration_seconds"`
	SNRDB             float64   `json:"snr_db"`
	AntiDeepfakeScore float64   `json:"anti_deepfake_score"`
	PIIScrubbed       bool      `json:"pii_scrubbed"`
	CleanAudioURI     string    `json:"clean_audio_uri"`
	CreatedAt         time.Time `json:"created_at"`
}

type SubmissionAudit struct {
	UserID              string    `json:"-"`
	AssignmentID        string    `json:"assignment_id"`
	ClipUUID            string    `json:"clip_uuid"`
	AudioSHA256         string    `json:"audio_sha256"`
	AuditSHA256         string    `json:"audit_sha256"`
	PayoutTransactionID string    `json:"payout_txn_id"`
	PayoutINR           string    `json:"payout_inr"`
	SubmittedAt         time.Time `json:"submitted_at"`
}

type SubmitResponse struct {
	ClipUUID          string             `json:"clip_uuid"`
	Status            string             `json:"status"`
	DurationSeconds   float64            `json:"duration_seconds"`
	SNRDB             float64            `json:"snr_db"`
	AntiDeepfakeScore float64            `json:"anti_deepfake_score"`
	AuditSHA256       string             `json:"audit_sha256"`
	PayoutTransaction wallet.Transaction `json:"payout_transaction"`
}

type QualityVerifier interface {
	Verify(ctx context.Context, audio []byte, snrDB, antiDeepfakeScore float64) error
}

type DevelopmentQualityVerifier struct{}

func (DevelopmentQualityVerifier) Verify(_ context.Context, _ []byte, _, _ float64) error {
	return nil
}

type UnavailableQualityVerifier struct{}

func (UnavailableQualityVerifier) Verify(context.Context, []byte, float64, float64) error {
	return ErrQualityVerifierUnavailable
}

type Repository interface {
	FindAssignment(ctx context.Context, userID, assignmentID string) (legal.Receipt, error)
	SubmitVoiceClip(
		ctx context.Context,
		userID string,
		assignmentID string,
		clip ClipRecord,
		audio []byte,
		audit SubmissionAudit,
		payoutPaise int64,
	) (wallet.Transaction, SubmissionAudit, error)
}

type Handler struct {
	repository Repository
	sessions   auth.SessionVerifier
	quality    QualityVerifier
	now        func() time.Time
}

func NewHandler(repository Repository, sessions auth.SessionVerifier, quality QualityVerifier, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}
	return &Handler{repository: repository, sessions: sessions, quality: quality, now: now}
}

func (handler *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/voice/prompts", handler.listPrompts)
	mux.HandleFunc("POST /v1/voice/clips/submit", handler.submitClip)
}

func (handler *Handler) listPrompts(w http.ResponseWriter, _ *http.Request) {
	prompts := curatedPrompts()
	writeJSON(w, http.StatusOK, map[string]any{"prompts": prompts})
}

func (handler *Handler) submitClip(w http.ResponseWriter, r *http.Request) {
	session, err := handler.sessions.Verify(auth.BearerToken(r))
	if err != nil {
		auth.WriteError(w, http.StatusUnauthorized, "unauthorized", "a valid session token is required")
		return
	}
	if handler.quality == nil {
		auth.WriteError(w, http.StatusServiceUnavailable, "quality_verifier_unavailable", "voice quality verification is not configured")
		return
	}

	var request struct {
		AssignmentID      string  `json:"assignment_id"`
		PromptID          string  `json:"prompt_id"`
		AudioBase64       string  `json:"audio_base64"`
		DurationSeconds   float64 `json:"duration_seconds"`
		SNRDB             float64 `json:"snr_db"`
		AntiDeepfakeScore float64 `json:"anti_deepfake_score"`
	}
	if err := decodeRequest(w, r, &request); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			auth.WriteError(w, http.StatusRequestEntityTooLarge, "request_too_large", "voice submission request exceeds the maximum size")
			return
		}
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if !ids.IsUUID(request.AssignmentID) {
		auth.WriteError(w, http.StatusBadRequest, "invalid_assignment_id", "assignment_id must be a UUID")
		return
	}
	prompt, ok := promptByID(request.PromptID)
	if !ok {
		auth.WriteError(w, http.StatusBadRequest, "invalid_prompt", "prompt_id is not an active recording prompt")
		return
	}
	if math.IsNaN(request.DurationSeconds) || math.IsInf(request.DurationSeconds, 0) ||
		math.IsNaN(request.SNRDB) || math.IsInf(request.SNRDB, 0) ||
		math.IsNaN(request.AntiDeepfakeScore) || math.IsInf(request.AntiDeepfakeScore, 0) {
		auth.WriteError(w, http.StatusBadRequest, "invalid_quality_metrics", "duration and quality metrics must be finite numbers")
		return
	}
	if len(request.AudioBase64) == 0 || base64.StdEncoding.DecodedLen(len(request.AudioBase64)) > MaxAudioBytes {
		auth.WriteError(w, http.StatusRequestEntityTooLarge, "audio_size_invalid", "audio payload must be non-empty and no larger than 5 MiB")
		return
	}
	audio, err := base64.StdEncoding.DecodeString(request.AudioBase64)
	if err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_audio", "audio_base64 must contain valid standard base64 data")
		return
	}
	if len(audio) > MaxAudioBytes {
		auth.WriteError(w, http.StatusRequestEntityTooLarge, "audio_size_invalid", "audio payload must be no larger than 5 MiB")
		return
	}
	actualDuration, err := pcmWAVDuration(audio)
	if err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_audio", err.Error())
		return
	}
	if actualDuration < MinClipDurationSeconds || actualDuration > MaxClipDurationSeconds ||
		request.DurationSeconds < MinClipDurationSeconds || request.DurationSeconds > MaxClipDurationSeconds ||
		math.Abs(actualDuration-request.DurationSeconds) > 0.25 {
		auth.WriteError(w, http.StatusUnprocessableEntity, "duration_invalid", "audio duration must be between 5 and 60 seconds and match duration_seconds")
		return
	}
	if request.SNRDB < MinSNRDB || request.SNRDB > 100 ||
		request.AntiDeepfakeScore < MinAntiDeepfakeScore || request.AntiDeepfakeScore > 1 {
		auth.WriteError(w, http.StatusUnprocessableEntity, "quality_gate_failed", "clip requires SNR >= 18.0 dB and anti_deepfake_score >= 0.85")
		return
	}
	if err := handler.quality.Verify(r.Context(), audio, request.SNRDB, request.AntiDeepfakeScore); err != nil {
		if errors.Is(err, ErrQualityVerifierUnavailable) {
			auth.WriteError(w, http.StatusServiceUnavailable, "quality_verifier_unavailable", "voice quality verification is not configured")
			return
		}
		if errors.Is(err, ErrQualityRejected) {
			auth.WriteError(w, http.StatusUnprocessableEntity, "quality_gate_failed", "clip did not pass voice quality verification")
			return
		}
		auth.WriteError(w, http.StatusInternalServerError, "quality_check_error", "could not verify voice quality")
		return
	}
	if _, err := handler.repository.FindAssignment(r.Context(), session.UserID, request.AssignmentID); err != nil {
		if errors.Is(err, ErrAssignmentNotFound) {
			auth.WriteError(w, http.StatusForbidden, "assignment_not_owned", "assignment_id must identify your signed IP assignment")
			return
		}
		auth.WriteError(w, http.StatusInternalServerError, "assignment_lookup_error", "could not verify signed IP assignment")
		return
	}

	clipUUID, err := ids.NewUUID()
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "clip_error", "could not create voice clip record")
		return
	}
	now := handler.now().UTC()
	audioDigest := sha256.Sum256(audio)
	audioSHA256 := hex.EncodeToString(audioDigest[:])
	auditInput := strings.Join([]string{
		session.UserID,
		request.AssignmentID,
		clipUUID,
		audioSHA256,
		now.Format(time.RFC3339Nano),
	}, "|")
	auditDigest := sha256.Sum256([]byte(auditInput))
	clip := ClipRecord{
		ClipUUID:          clipUUID,
		PromptID:          prompt.PromptID,
		LanguageDialect:   prompt.LanguageDialect,
		DomainCategory:    prompt.DomainCategory,
		DurationSeconds:   actualDuration,
		SNRDB:             request.SNRDB,
		AntiDeepfakeScore: request.AntiDeepfakeScore,
		PIIScrubbed:       false,
		CleanAudioURI:     "pending://vault-b/voice-clips/" + clipUUID,
		CreatedAt:         now,
	}
	audit := SubmissionAudit{
		AssignmentID: request.AssignmentID,
		ClipUUID:     clipUUID,
		AudioSHA256:  audioSHA256,
		AuditSHA256:  hex.EncodeToString(auditDigest[:]),
		SubmittedAt:  now,
	}
	transaction, savedAudit, err := handler.repository.SubmitVoiceClip(
		r.Context(),
		session.UserID,
		request.AssignmentID,
		clip,
		audio,
		audit,
		prompt.payoutPaise,
	)
	if err != nil {
		if errors.Is(err, ErrAssignmentNotFound) {
			auth.WriteError(w, http.StatusForbidden, "assignment_not_owned", "assignment_id must identify your signed IP assignment")
			return
		}
		if errors.Is(err, ErrAlreadySubmitted) {
			auth.WriteError(w, http.StatusConflict, "assignment_already_used", "this signed assignment has already received a voice submission payout")
			return
		}
		auth.WriteError(w, http.StatusInternalServerError, "submission_error", "could not save voice submission and wallet credit")
		return
	}
	auth.WriteJSON(w, http.StatusCreated, SubmitResponse{
		ClipUUID:          clipUUID,
		Status:            "ACCEPTED",
		DurationSeconds:   actualDuration,
		SNRDB:             request.SNRDB,
		AntiDeepfakeScore: request.AntiDeepfakeScore,
		AuditSHA256:       savedAudit.AuditSHA256,
		PayoutTransaction: transaction,
	})
}

func curatedPrompts() []Prompt {
	return []Prompt{
		{
			PromptID: "cg-agriculture-01", LanguageDialect: "Chhattisgarhi", DomainCategory: "AGRICULTURE",
			PromptText: "Describe how farmers in your area decide when to sow paddy and what signs of rain they watch for.",
			PayoutINR:  "25.00", payoutPaise: 2500,
		},
		{
			PromptID: "hi-agriculture-02", LanguageDialect: "Hindi", DomainCategory: "AGRICULTURE",
			PromptText: "Explain how you compare seed varieties and fertilizers before the next growing season.",
			PayoutINR:  "30.00", payoutPaise: 3000,
		},
		{
			PromptID: "hi-electrical-01", LanguageDialect: "Hindi", DomainCategory: "ELECTRICAL_REPAIR",
			PromptText: "Talk through the safety checks you make before diagnosing a household electrical fault.",
			PayoutINR:  "40.00", payoutPaise: 4000,
		},
		{
			PromptID: "cg-commerce-01", LanguageDialect: "Chhattisgarhi", DomainCategory: "LOCAL_COMMERCE",
			PromptText: "Describe a typical conversation between a shopkeeper and a customer buying daily essentials.",
			PayoutINR:  "15.00", payoutPaise: 1500,
		},
		{
			PromptID: "hi-commerce-02", LanguageDialect: "Hindi", DomainCategory: "LOCAL_COMMERCE",
			PromptText: "Explain how a local market seller describes produce quality, quantity, and price.",
			PayoutINR:  "20.00", payoutPaise: 2000,
		},
	}
}

func promptByID(promptID string) (Prompt, bool) {
	for _, prompt := range curatedPrompts() {
		if prompt.PromptID == promptID {
			return prompt, true
		}
	}
	return Prompt{}, false
}

func decodeRequest(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func pcmWAVDuration(audio []byte) (float64, error) {
	if len(audio) < 44 || !bytes.Equal(audio[:4], []byte("RIFF")) || !bytes.Equal(audio[8:12], []byte("WAVE")) {
		return 0, errors.New("audio must be a PCM WAV recording")
	}
	declaredSize := uint64(binary.LittleEndian.Uint32(audio[4:8])) + 8
	if declaredSize != uint64(len(audio)) {
		return 0, errors.New("WAV length does not match its RIFF header")
	}

	var (
		formatFound   bool
		dataFound     bool
		channels      uint16
		sampleRate    uint32
		byteRate      uint32
		blockAlign    uint16
		bitsPerSample uint16
		dataSize      uint32
	)
	for offset := 12; offset+8 <= len(audio); {
		chunkID := string(audio[offset : offset+4])
		chunkSize := binary.LittleEndian.Uint32(audio[offset+4 : offset+8])
		chunkStart := offset + 8
		chunkEnd := uint64(chunkStart) + uint64(chunkSize)
		if chunkEnd > uint64(len(audio)) {
			return 0, errors.New("WAV contains an incomplete chunk")
		}
		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return 0, errors.New("WAV format chunk is invalid")
			}
			format := binary.LittleEndian.Uint16(audio[chunkStart : chunkStart+2])
			channels = binary.LittleEndian.Uint16(audio[chunkStart+2 : chunkStart+4])
			sampleRate = binary.LittleEndian.Uint32(audio[chunkStart+4 : chunkStart+8])
			byteRate = binary.LittleEndian.Uint32(audio[chunkStart+8 : chunkStart+12])
			blockAlign = binary.LittleEndian.Uint16(audio[chunkStart+12 : chunkStart+14])
			bitsPerSample = binary.LittleEndian.Uint16(audio[chunkStart+14 : chunkStart+16])
			formatFound = format == 1
		case "data":
			dataSize = chunkSize
			dataFound = true
		}
		offset = int(chunkEnd)
		if chunkSize%2 != 0 {
			offset++
		}
	}
	if !formatFound || !dataFound || channels != 1 || bitsPerSample != 16 ||
		sampleRate < 8000 || sampleRate > 48000 || blockAlign != channels*2 ||
		byteRate != sampleRate*uint32(blockAlign) || dataSize == 0 || dataSize%uint32(blockAlign) != 0 {
		return 0, errors.New("WAV must contain mono 16-bit PCM audio sampled between 8 and 48 kHz")
	}
	return float64(dataSize) / float64(byteRate), nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func SortAudits(audits []SubmissionAudit) {
	sort.Slice(audits, func(i, j int) bool {
		return audits[i].SubmittedAt.After(audits[j].SubmittedAt)
	})
}

func FormatPayoutPaise(paise int64) string {
	return fmt.Sprintf("%d.%02d", paise/100, paise%100)
}
