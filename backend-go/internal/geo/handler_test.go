package geo_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/geo"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/legal"
	"github.com/tattvashila-labs/traksha-backend/internal/memory"
)

func TestSubmitGeoProofCreditsWalletAndAppendsArchiveAudit(t *testing.T) {
	server, store, userID, assignmentID, token, mission := newGeoServer(t)
	response := submitProof(server, token, validProofRequest(t, assignmentID, mission, mission.Latitude))
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	var result geo.SubmitResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "ACCEPTED" || result.ProofUUID == "" ||
		result.ProofSHA256 == "" || result.Payout.EngineSource != "GEO" ||
		result.Payout.AmountPaise != 2500 {
		t.Fatalf("unexpected geo proof response: %+v", result)
	}
	if store.WalletBalance(userID) != 2500 {
		t.Fatalf("wallet balance = %d, want 2500", store.WalletBalance(userID))
	}
	if err := store.ValidateJournal(); err != nil {
		t.Fatalf("wallet journal is unbalanced: %v", err)
	}

	feed, err := store.ListFeed(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.GeoProofs) != 1 {
		t.Fatalf("geo archive entries = %d, want 1", len(feed.GeoProofs))
	}
	audit := feed.GeoProofs[0]
	if audit.AssignmentID != assignmentID || audit.MissionID != mission.MissionID ||
		audit.ProofUUID != result.ProofUUID || audit.ProofSHA256 != result.ProofSHA256 {
		t.Fatalf("archive audit does not match the accepted proof: %+v", audit)
	}

	replay := submitProof(server, token, validProofRequest(t, assignmentID, mission, mission.Latitude))
	if replay.Code != http.StatusConflict || store.WalletBalance(userID) != 2500 {
		t.Fatalf("replayed proof status=%d balance=%d", replay.Code, store.WalletBalance(userID))
	}

	secondAssignmentID, err := ids.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	secondItemID, err := ids.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveReceipt(context.Background(), legal.Receipt{
		AssignmentID:         secondAssignmentID,
		UserID:               userID,
		CommercialItemUUID:   secondItemID,
		AgreementVersion:     legal.AgreementVersion,
		CreatedAt:            time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC),
		SignedContractSHA256: strings.Repeat("c", 64),
	}); err != nil {
		t.Fatal(err)
	}
	duplicateMission := submitProof(server, token, validProofRequest(t, secondAssignmentID, mission, mission.Latitude))
	if duplicateMission.Code != http.StatusConflict || store.WalletBalance(userID) != 2500 {
		t.Fatalf("duplicate mission status=%d balance=%d", duplicateMission.Code, store.WalletBalance(userID))
	}
}

func TestSubmitGeoProofRejectsOutOfRadiusLocation(t *testing.T) {
	server, store, userID, assignmentID, token, mission := newGeoServer(t)
	outsideLatitude := mission.Latitude + 0.01
	response := submitProof(server, token, validProofRequest(t, assignmentID, mission, outsideLatitude))
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if store.WalletBalance(userID) != 0 {
		t.Fatal("out-of-radius proof changed the wallet balance")
	}
	feed, err := store.ListFeed(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.GeoProofs) != 0 {
		t.Fatalf("out-of-radius proof created %d archive entries", len(feed.GeoProofs))
	}
}

func TestNearbyMissionsRequireAuthenticationAndReturnInRangePayouts(t *testing.T) {
	server, _, _, _, token, mission := newGeoServer(t)
	unauthorized := httptest.NewRecorder()
	server.ServeHTTP(unauthorized, httptest.NewRequest(
		http.MethodGet,
		"/v1/geo/missions/nearby?lat=21.2514&lng=81.6296",
		nil,
	))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized nearby status = %d", unauthorized.Code)
	}

	request := httptest.NewRequest(
		http.MethodGet,
		"/v1/geo/missions/nearby?lat=21.2514&lng=81.6296",
		nil,
	)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("nearby status = %d, body = %s", response.Code, response.Body.String())
	}
	var result struct {
		Missions []geo.Mission `json:"missions"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Missions) == 0 || result.Missions[0].MissionID != mission.MissionID {
		t.Fatalf("nearby response did not contain expected mission: %+v", result.Missions)
	}
}

func newGeoServer(t *testing.T) (*http.ServeMux, *memory.Store, string, string, string, geo.Mission) {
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
	server := http.NewServeMux()
	geo.NewHandler(store, sessions, func() time.Time { return now }).Register(server)
	return server, store, user.ID, assignmentID, token, geo.DefaultMissions()[0]
}

func validProofRequest(t *testing.T, assignmentID string, mission geo.Mission, latitude float64) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"assignment_id": assignmentID,
		"mission_id":    mission.MissionID,
		"latitude":      latitude,
		"longitude":     mission.Longitude,
		"accel_norm":    9.81,
		"gyro_norm":     0.2,
		"image_sha256":  strings.Repeat("b", 64),
		"pii_blurred":   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func submitProof(server *http.ServeMux, token string, body []byte) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/v1/geo/missions/submit", bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	return response
}
