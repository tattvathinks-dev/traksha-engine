package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type testRepository struct {
	user               User
	phoneHash          string
	deviceHardwareHash string
}

func (repository *testRepository) FindOrCreateUser(_ context.Context, phoneHash, deviceHash string, createdAt time.Time) (User, error) {
	repository.phoneHash = phoneHash
	repository.deviceHardwareHash = deviceHash
	repository.user = User{ID: "123e4567-e89b-42d3-a456-426614174000", PhoneSHA256: phoneHash, DeviceHardwareHash: deviceHash, CreatedAt: createdAt}
	return repository.user, nil
}

func TestVerifyOTPHashesIdentityAndIssuesSession(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	sessions, err := NewSessionManager(bytes.Repeat([]byte{7}, 32), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	repository := &testRepository{}
	handler := NewHandler(repository, sessions, true, func() time.Time { return now })
	mux := http.NewServeMux()
	handler.Register(mux)

	const phone = "+919876543210"
	body := `{"phone":"` + phone + `","otp":"123456","device_hardware_id":"device-01","play_integrity_token":"local-token"}`
	request := httptest.NewRequest(http.MethodPost, "/v1/auth/otp/verify", bytes.NewBufferString(body))
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	var result struct {
		UserID       string `json:"user_id"`
		SessionToken string `json:"session_token"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	phoneDigest := sha256.Sum256([]byte(phone))
	deviceDigest := sha256.Sum256([]byte("device-01"))
	if repository.phoneHash != hex.EncodeToString(phoneDigest[:]) || repository.deviceHardwareHash != hex.EncodeToString(deviceDigest[:]) {
		t.Fatal("repository received a raw identity value or unexpected hash")
	}
	if bytes.Contains(response.Body.Bytes(), []byte(phone)) {
		t.Fatal("response contains the raw phone number")
	}
	session, err := sessions.Verify(result.SessionToken)
	if err != nil || session.UserID != result.UserID || !session.OTPVerifiedAt.Equal(now) {
		t.Fatalf("issued session is invalid: session=%+v err=%v", session, err)
	}
}
