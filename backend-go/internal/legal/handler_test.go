package legal_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/legal"
	"github.com/tattvashila-labs/traksha-backend/internal/memory"
)

func TestSignAssignmentReturnsDeterministicReceiptHash(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	sessions, err := auth.NewSessionManager(bytes.Repeat([]byte{9}, 32), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	userID, err := ids.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := sessions.Issue(userID, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	legal.NewHandler(memory.NewStore(), sessions, func() time.Time { return now }).Register(mux)
	body := `{"user_id":"` + userID + `","commercial_item_uuid":"123e4567-e89b-42d3-a456-426614174000","consent_voiceprint_base64":"` +
		base64.StdEncoding.EncodeToString([]byte("consent")) + `","play_integrity_token":"integrity"}`
	request := httptest.NewRequest(http.MethodPost, "/v1/legal/ip-assignment/sign", strings.NewReader(body))
	request.RemoteAddr = "192.0.2.5:12345"
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	var receipt legal.Receipt
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		userID,
		"123e4567-e89b-42d3-a456-426614174000",
		legal.AgreementVersion,
		now.Format(time.RFC3339Nano),
		"192.0.2.5",
	}, "|")
	expected := sha256.Sum256([]byte(input))
	if receipt.SignedContractSHA256 != hex.EncodeToString(expected[:]) {
		t.Fatalf("receipt hash = %s, expected %s", receipt.SignedContractSHA256, hex.EncodeToString(expected[:]))
	}
	if !strings.HasPrefix(receipt.ConsentVoiceprintURI, "pending://vault-a/voiceprints/sha256/") {
		t.Fatalf("unexpected consent voiceprint URI: %s", receipt.ConsentVoiceprintURI)
	}
}
