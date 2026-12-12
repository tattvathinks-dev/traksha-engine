package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	sessionIssuer = "traksha-core-api"
	sessionTTL    = 24 * time.Hour
)

var phonePattern = regexp.MustCompile(`^\+?[1-9][0-9]{7,14}$`)

type User struct {
	ID                 string
	PhoneSHA256        string
	DeviceHardwareHash string
	CreatedAt          time.Time
}

type Repository interface {
	FindOrCreateUser(ctx context.Context, phoneSHA256, deviceHardwareHash string, createdAt time.Time) (User, error)
}

type Session struct {
	UserID        string
	OTPVerifiedAt time.Time
}

type SessionVerifier interface {
	Verify(token string) (Session, error)
}

type sessionClaims struct {
	Issuer    string `json:"iss"`
	Subject   string `json:"sub"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
	AuthTime  int64  `json:"auth_time"`
}

type SessionManager struct {
	key []byte
	now func() time.Time
}

func NewSessionManager(key []byte, now func() time.Time) (*SessionManager, error) {
	if len(key) < 32 {
		return nil, errors.New("session signing key must be at least 32 bytes")
	}
	if now == nil {
		now = time.Now
	}
	return &SessionManager{key: append([]byte(nil), key...), now: now}, nil
}

func (manager *SessionManager) Issue(userID string, otpVerifiedAt time.Time) (string, time.Time, error) {
	now := manager.now().UTC()
	expiresAt := now.Add(sessionTTL)
	claims := sessionClaims{
		Issuer:    sessionIssuer,
		Subject:   userID,
		IssuedAt:  now.Unix(),
		ExpiresAt: expiresAt.Unix(),
		AuthTime:  otpVerifiedAt.UTC().Unix(),
	}
	header, err := encodeSegment(map[string]string{"alg": "HS256", "typ": "JWT"})
	if err != nil {
		return "", time.Time{}, err
	}
	payload, err := encodeSegment(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	unsigned := header + "." + payload
	signature := manager.sign(unsigned)
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), expiresAt, nil
}

func (manager *SessionManager) Verify(token string) (Session, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Session{}, errors.New("invalid session token")
	}
	unsigned := parts[0] + "." + parts[1]
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(signature, manager.sign(unsigned)) {
		return Session{}, errors.New("invalid session signature")
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Session{}, errors.New("invalid session header")
	}
	var header struct {
		Algorithm string `json:"alg"`
		Type      string `json:"typ"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Algorithm != "HS256" || header.Type != "JWT" {
		return Session{}, errors.New("invalid session header")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Session{}, errors.New("invalid session claims")
	}
	var claims sessionClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Session{}, errors.New("invalid session claims")
	}
	now := manager.now().UTC().Unix()
	if claims.Issuer != sessionIssuer || claims.Subject == "" || claims.AuthTime <= 0 ||
		claims.IssuedAt > now+30 || claims.ExpiresAt <= now || claims.ExpiresAt <= claims.IssuedAt {
		return Session{}, errors.New("expired or invalid session")
	}
	return Session{UserID: claims.Subject, OTPVerifiedAt: time.Unix(claims.AuthTime, 0).UTC()}, nil
}

func (manager *SessionManager) sign(value string) []byte {
	mac := hmac.New(sha256.New, manager.key)
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func encodeSegment(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

type Handler struct {
	repository Repository
	sessions   *SessionManager
	mockOTP    bool
	now        func() time.Time
}

func NewHandler(repository Repository, sessions *SessionManager, mockOTP bool, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}
	return &Handler{repository: repository, sessions: sessions, mockOTP: mockOTP, now: now}
}

func (handler *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/auth/otp/verify", handler.verifyOTP)
}

func (handler *Handler) verifyOTP(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Phone              string `json:"phone"`
		OTP                string `json:"otp"`
		DeviceHardwareID   string `json:"device_hardware_id"`
		PlayIntegrityToken string `json:"play_integrity_token"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	phone := strings.TrimSpace(request.Phone)
	deviceID := strings.TrimSpace(request.DeviceHardwareID)
	if !phonePattern.MatchString(phone) || len(deviceID) == 0 || len(deviceID) > 256 {
		writeError(w, http.StatusBadRequest, "invalid_request", "phone or device_hardware_id is invalid")
		return
	}
	if len(request.PlayIntegrityToken) == 0 || len(request.PlayIntegrityToken) > 8192 {
		writeError(w, http.StatusBadRequest, "invalid_request", "play_integrity_token is required")
		return
	}
	if !handler.mockOTP {
		writeError(w, http.StatusServiceUnavailable, "otp_provider_unavailable", "OTP verification is not configured")
		return
	}
	if request.OTP != "123456" {
		writeError(w, http.StatusUnauthorized, "invalid_otp", "OTP verification failed")
		return
	}

	now := handler.now().UTC()
	phoneHash := sha256.Sum256([]byte(phone))
	deviceHash := sha256.Sum256([]byte(deviceID))
	user, err := handler.repository.FindOrCreateUser(r.Context(), hex.EncodeToString(phoneHash[:]), hex.EncodeToString(deviceHash[:]), now)
	if err != nil {
		if errors.Is(err, ErrIdentityConflict) {
			writeError(w, http.StatusConflict, "identity_conflict", "phone and device are already bound to different identities")
			return
		}
		writeError(w, http.StatusInternalServerError, "identity_store_error", "could not create or retrieve user")
		return
	}

	token, expiresAt, err := handler.sessions.Issue(user.ID, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "session_error", "could not issue session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":       user.ID,
		"session_token": token,
		"token_type":    "Bearer",
		"expires_at":    expiresAt.Format(time.RFC3339),
	})
}

var ErrIdentityConflict = errors.New("identity hashes conflict")

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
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

func DecodeJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	return decodeJSON(w, r, destination)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func WriteJSON(w http.ResponseWriter, status int, value any) {
	writeJSON(w, status, value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}

func WriteError(w http.ResponseWriter, status int, code, message string) {
	writeError(w, status, code, message)
}

func BearerToken(r *http.Request) string {
	value := r.Header.Get("Authorization")
	parts := strings.SplitN(value, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}
