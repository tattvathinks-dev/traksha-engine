package voice_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/archive"
	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/legal"
	"github.com/tattvashila-labs/traksha-backend/internal/memory"
	"github.com/tattvashila-labs/traksha-backend/internal/voice"
)

type submitRequest struct {
	AssignmentID      string  `json:"assignment_id"`
	PromptID          string  `json:"prompt_id"`
	AudioBase64       string  `json:"audio_base64"`
	DurationSeconds   float64 `json:"duration_seconds"`
	SNRDB             float64 `json:"snr_db"`
	AntiDeepfakeScore float64 `json:"anti_deepfake_score"`
}

func TestSubmitClipCreditsWalletAndCreatesDetachedArchiveAudit(t *testing.T) {
	server, store, userID, assignmentID, token := newVoiceServer(t)
	audio := wavPCM(10)
	body, err := json.Marshal(submitRequest{
		AssignmentID:      assignmentID,
		PromptID:          "cg-agriculture-01",
		AudioBase64:       base64.StdEncoding.EncodeToString(audio),
		DurationSeconds:   10,
		SNRDB:             22,
		AntiDeepfakeScore: 0.91,
	})
	if err != nil {
		t.Fatal(err)
	}

	response := postClip(server, token, body)
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var result voice.SubmitResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "ACCEPTED" || result.PayoutTransaction.EngineSource != "VOICE" ||
		result.PayoutTransaction.AmountPaise != 2500 || result.AuditSHA256 == "" {
		t.Fatalf("unexpected submission response: %+v", result)
	}
	storedAudio, ok := store.VoiceClipAudio(result.ClipUUID)
	if !ok || !bytes.Equal(storedAudio, audio) {
		t.Fatal("anonymized Vault B clip storage did not retain the submitted audio")
	}

	ledger, err := store.ListLedger(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger) != 1 || ledger[0].AmountPaise != 2500 || store.WalletBalance(userID) != 2500 {
		t.Fatalf("voice submission did not credit the wallet exactly once: ledger=%+v", ledger)
	}
	if err := store.ValidateJournal(); err != nil {
		t.Fatalf("wallet journal is unbalanced: %v", err)
	}

	feed, err := store.ListFeed(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.IPAssignments) != 1 || len(feed.VoiceSubmissions) != 1 ||
		feed.VoiceSubmissions[0].ClipUUID != result.ClipUUID ||
		feed.VoiceSubmissions[0].AuditSHA256 != result.AuditSHA256 {
		t.Fatalf("archive feed is missing the signed receipt or voice audit: %+v", feed)
	}
	if feed.VoiceSubmissions[0].UserID != userID {
		t.Fatal("Vault A audit mapping did not retain the user association")
	}

	replay := postClip(server, token, body)
	if replay.Code != http.StatusConflict || store.WalletBalance(userID) != 2500 {
		t.Fatalf("replayed assignment status=%d balance=%d", replay.Code, store.WalletBalance(userID))
	}
}

func TestSubmitClipRejectsQualityAndDurationFailures(t *testing.T) {
	tests := []struct {
		name     string
		snrDB    float64
		deepfake float64
		duration float64
	}{
		{name: "low SNR", snrDB: 17.99, deepfake: 0.95, duration: 10},
		{name: "low anti-deepfake score", snrDB: 20, deepfake: 0.849, duration: 10},
		{name: "duration does not match WAV", snrDB: 20, deepfake: 0.9, duration: 9},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server, store, userID, assignmentID, token := newVoiceServer(t)
			body, err := json.Marshal(submitRequest{
				AssignmentID:      assignmentID,
				PromptID:          "hi-electrical-01",
				AudioBase64:       base64.StdEncoding.EncodeToString(wavPCM(10)),
				DurationSeconds:   test.duration,
				SNRDB:             test.snrDB,
				AntiDeepfakeScore: test.deepfake,
			})
			if err != nil {
				t.Fatal(err)
			}
			response := postClip(server, token, body)
			if response.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			if store.WalletBalance(userID) != 0 {
				t.Fatal("rejected clip changed the wallet balance")
			}
		})
	}
}

func TestSubmitClipRequiresOwnedSignedAssignment(t *testing.T) {
	server, store, userID, _, token := newVoiceServer(t)

	otherUser, err := store.FindOrCreateUser(
		context.Background(),
		strings.Repeat("3", 64),
		strings.Repeat("4", 64),
		time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatal(err)
	}
	unknownAssignmentID, err := ids.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	foreignAssignmentID, err := ids.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	foreignItemID, err := ids.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveReceipt(context.Background(), legal.Receipt{
		AssignmentID:         foreignAssignmentID,
		UserID:               otherUser.ID,
		CommercialItemUUID:   foreignItemID,
		AgreementVersion:     legal.AgreementVersion,
		CreatedAt:            time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC),
		SignedContractSHA256: strings.Repeat("b", 64),
	}); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name         string
		assignmentID string
	}{
		{name: "unknown assignment", assignmentID: unknownAssignmentID},
		{name: "assignment owned by another user", assignmentID: foreignAssignmentID},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(submitRequest{
				AssignmentID:      test.assignmentID,
				PromptID:          "cg-agriculture-01",
				AudioBase64:       base64.StdEncoding.EncodeToString(wavPCM(10)),
				DurationSeconds:   10,
				SNRDB:             22,
				AntiDeepfakeScore: 0.91,
			})
			if err != nil {
				t.Fatal(err)
			}
			response := postClip(server, token, body)
			if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			if store.WalletBalance(userID) != 0 {
				t.Fatal("submission without an owned signed assignment changed the wallet balance")
			}
		})
	}
}

func TestVoicePromptsHaveCuratedRegionalPayouts(t *testing.T) {
	server, _, _, _, _ := newVoiceServer(t)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/voice/prompts", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
	var result struct {
		Prompts []voice.Prompt `json:"prompts"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Prompts) < 3 {
		t.Fatalf("expected curated prompts, got %d", len(result.Prompts))
	}
	for _, prompt := range result.Prompts {
		if prompt.LanguageDialect == "" || prompt.DomainCategory == "" || prompt.PromptText == "" {
			t.Fatalf("incomplete prompt: %+v", prompt)
		}
		payout, err := strconv.ParseFloat(prompt.PayoutINR, 64)
		if err != nil || payout < 15 || payout > 40 {
			t.Fatalf("prompt payout is outside INR 15.00-40.00: %+v", prompt)
		}
	}
}

func TestArchiveFeedRequiresSessionAndReturnsEmptyCollections(t *testing.T) {
	server, _, userID, _, token := newVoiceServer(t)

	unauthorized := httptest.NewRecorder()
	server.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/v1/archive/feed", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized archive status = %d", unauthorized.Code)
	}

	request := httptest.NewRequest(http.MethodGet, "/v1/archive/feed", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("archive status = %d, body = %s", response.Code, response.Body.String())
	}
	var feed archive.Feed
	if err := json.Unmarshal(response.Body.Bytes(), &feed); err != nil {
		t.Fatal(err)
	}
	if feed.UserID != userID || feed.IPAssignments == nil ||
		feed.VoiceSubmissions == nil || feed.SandboxStatusLogs == nil {
		t.Fatalf("archive feed is missing account data or non-null collections: %+v", feed)
	}
}

func TestSubmitClipRequiresAuthentication(t *testing.T) {
	server, _, _, assignmentID, _ := newVoiceServer(t)
	body, err := json.Marshal(submitRequest{
		AssignmentID:      assignmentID,
		PromptID:          "cg-agriculture-01",
		AudioBase64:       base64.StdEncoding.EncodeToString(wavPCM(10)),
		DurationSeconds:   10,
		SNRDB:             22,
		AntiDeepfakeScore: 0.91,
	})
	if err != nil {
		t.Fatal(err)
	}

	response := postClip(server, "", body)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func newVoiceServer(t *testing.T) (*http.ServeMux, *memory.Store, string, string, string) {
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
	voice.NewHandler(store, sessions, voice.DevelopmentQualityVerifier{}, func() time.Time { return now }).Register(mux)
	archive.NewHandler(store, sessions).Register(mux)
	return mux, store, user.ID, assignmentID, token
}

func postClip(server *http.ServeMux, token string, body []byte) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/v1/voice/clips/submit", bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	return response
}

func wavPCM(durationSeconds int) []byte {
	const sampleRate = 16_000
	const bytesPerSample = 2
	dataSize := sampleRate * bytesPerSample * durationSeconds
	audio := make([]byte, 44+dataSize)
	copy(audio[0:4], "RIFF")
	binary.LittleEndian.PutUint32(audio[4:8], uint32(len(audio)-8))
	copy(audio[8:12], "WAVE")
	copy(audio[12:16], "fmt ")
	binary.LittleEndian.PutUint32(audio[16:20], 16)
	binary.LittleEndian.PutUint16(audio[20:22], 1)
	binary.LittleEndian.PutUint16(audio[22:24], 1)
	binary.LittleEndian.PutUint32(audio[24:28], sampleRate)
	binary.LittleEndian.PutUint32(audio[28:32], sampleRate*bytesPerSample)
	binary.LittleEndian.PutUint16(audio[32:34], bytesPerSample)
	binary.LittleEndian.PutUint16(audio[34:36], 16)
	copy(audio[36:40], "data")
	binary.LittleEndian.PutUint32(audio[40:44], uint32(dataSize))
	return audio
}
