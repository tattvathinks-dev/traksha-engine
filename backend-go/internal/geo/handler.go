package geo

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
	"strconv"
	"strings"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/archive"
	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/wallet"
)

const (
	MinPayoutPaise    int64 = 2500
	MaxPayoutPaise    int64 = 6000
	MaxMissionRadiusM       = 5000
	EarthRadiusMeters       = 6371000
)

var (
	ErrMissionNotFound     = errors.New("geo mission not found")
	ErrAssignmentNotFound  = errors.New("signed assignment not found for user")
	ErrMissionAlreadyFiled = errors.New("user already submitted proof for this mission")
	ErrOutsideGeofence     = errors.New("geo proof is outside the mission geofence")
	imageHashPattern       = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
)

type Mission struct {
	MissionID      string    `json:"mission_id"`
	Category       string    `json:"category"`
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	Latitude       float64   `json:"latitude"`
	Longitude      float64   `json:"longitude"`
	RadiusMeters   int       `json:"radius_meters"`
	PayoutINR      string    `json:"payout_inr"`
	ExpiresAt      time.Time `json:"expires_at"`
	DistanceMeters float64   `json:"distance_meters"`
	PayoutPaise    int64     `json:"-"`
}

type ProofRecord struct {
	ProofUUID   string    `json:"proof_uuid"`
	MissionID   string    `json:"mission_id"`
	ImageSHA256 string    `json:"image_sha256"`
	ProofSHA256 string    `json:"proof_sha256"`
	PIIBlurred  bool      `json:"pii_blurred"`
	CreatedAt   time.Time `json:"created_at"`
}

type SubmitResponse struct {
	ProofUUID      string             `json:"proof_uuid"`
	Status         string             `json:"status"`
	DistanceMeters float64            `json:"distance_meters"`
	ProofSHA256    string             `json:"proof_sha256"`
	Payout         wallet.Transaction `json:"payout_transaction"`
}

type Repository interface {
	ListNearby(ctx context.Context, latitude, longitude float64) ([]Mission, error)
	FindMission(ctx context.Context, missionID string) (Mission, error)
	SubmitGeoProof(
		ctx context.Context,
		userID, assignmentID string,
		latitude, longitude float64,
		proof ProofRecord,
	) (wallet.Transaction, archive.GeoProofAudit, error)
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
	mux.HandleFunc("GET /v1/geo/missions/nearby", handler.nearby)
	mux.HandleFunc("POST /v1/geo/missions/submit", handler.submit)
}

func (handler *Handler) nearby(w http.ResponseWriter, r *http.Request) {
	if _, ok := handler.authenticate(w, r); !ok {
		return
	}
	latitude, err := parseCoordinate(r.URL.Query().Get("lat"), -90, 90)
	if err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_latitude", "lat must be a number between -90 and 90")
		return
	}
	longitude, err := parseCoordinate(r.URL.Query().Get("lng"), -180, 180)
	if err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_longitude", "lng must be a number between -180 and 180")
		return
	}
	missions, err := handler.repository.ListNearby(r.Context(), latitude, longitude)
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "mission_lookup_error", "could not retrieve nearby geo missions")
		return
	}
	auth.WriteJSON(w, http.StatusOK, map[string]any{"missions": missions})
}

func (handler *Handler) submit(w http.ResponseWriter, r *http.Request) {
	session, ok := handler.authenticate(w, r)
	if !ok {
		return
	}
	var request struct {
		AssignmentID string   `json:"assignment_id"`
		MissionID    string   `json:"mission_id"`
		Latitude     *float64 `json:"latitude"`
		Longitude    *float64 `json:"longitude"`
		AccelNorm    *float64 `json:"accel_norm"`
		GyroNorm     *float64 `json:"gyro_norm"`
		ImageSHA256  string   `json:"image_sha256"`
		PIIBlurred   bool     `json:"pii_blurred"`
	}
	if err := auth.DecodeJSON(w, r, &request); err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if !ids.IsUUID(request.AssignmentID) || !ids.IsUUID(request.MissionID) {
		auth.WriteError(w, http.StatusBadRequest, "invalid_ids", "assignment_id and mission_id must be UUIDs")
		return
	}
	if request.Latitude == nil || request.Longitude == nil ||
		!validCoordinates(*request.Latitude, *request.Longitude) {
		auth.WriteError(w, http.StatusBadRequest, "invalid_coordinates", "latitude and longitude must be valid geographic coordinates")
		return
	}
	if request.AccelNorm == nil || request.GyroNorm == nil ||
		math.IsNaN(*request.AccelNorm) || math.IsInf(*request.AccelNorm, 0) ||
		math.IsNaN(*request.GyroNorm) || math.IsInf(*request.GyroNorm, 0) ||
		*request.AccelNorm < 7 || *request.AccelNorm > 13 ||
		*request.GyroNorm < 0 || *request.GyroNorm > 35 {
		auth.WriteError(w, http.StatusUnprocessableEntity, "invalid_imu_telemetry", "live IMU telemetry must include accel_norm between 7 and 13 m/s² and gyro_norm between 0 and 35 rad/s")
		return
	}
	if !imageHashPattern.MatchString(request.ImageSHA256) {
		auth.WriteError(w, http.StatusBadRequest, "invalid_image_hash", "image_sha256 must be a 64-character SHA-256 hex digest")
		return
	}
	if !request.PIIBlurred {
		auth.WriteError(w, http.StatusUnprocessableEntity, "pii_blur_required", "image must be PII-blurred before submission")
		return
	}

	mission, err := handler.repository.FindMission(r.Context(), request.MissionID)
	if err != nil {
		if errors.Is(err, ErrMissionNotFound) {
			auth.WriteError(w, http.StatusNotFound, "mission_not_found", "geo mission is not available")
			return
		}
		auth.WriteError(w, http.StatusInternalServerError, "mission_lookup_error", "could not verify geo mission")
		return
	}
	now := handler.now().UTC()
	if !mission.ExpiresAt.After(now) {
		auth.WriteError(w, http.StatusGone, "mission_expired", "geo mission has expired")
		return
	}
	if mission.RadiusMeters < 1 || mission.RadiusMeters > MaxMissionRadiusM {
		auth.WriteError(w, http.StatusInternalServerError, "mission_configuration_error", "geo mission radius is invalid")
		return
	}
	distance := DistanceMeters(mission.Latitude, mission.Longitude, *request.Latitude, *request.Longitude)
	if distance > float64(mission.RadiusMeters) {
		auth.WriteError(w, http.StatusUnprocessableEntity, "outside_geofence", "current location is outside the mission geofence")
		return
	}

	proofUUID, err := ids.NewUUID()
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "proof_error", "could not create geo proof")
		return
	}
	imageSHA256 := strings.ToLower(request.ImageSHA256)
	proofInput := fmt.Sprintf(
		"%s|%s|%.6f|%.6f|%.5f|%.5f|%s|%s",
		proofUUID,
		request.MissionID,
		*request.Latitude,
		*request.Longitude,
		*request.AccelNorm,
		*request.GyroNorm,
		imageSHA256,
		now.Format(time.RFC3339Nano),
	)
	proofDigest := sha256.Sum256([]byte(proofInput))
	proof := ProofRecord{
		ProofUUID:   proofUUID,
		MissionID:   request.MissionID,
		ImageSHA256: imageSHA256,
		ProofSHA256: hex.EncodeToString(proofDigest[:]),
		PIIBlurred:  true,
		CreatedAt:   now,
	}
	transaction, audit, err := handler.repository.SubmitGeoProof(
		r.Context(),
		session.UserID,
		request.AssignmentID,
		*request.Latitude,
		*request.Longitude,
		proof,
	)
	if err != nil {
		switch {
		case errors.Is(err, ErrAssignmentNotFound):
			auth.WriteError(w, http.StatusForbidden, "assignment_not_owned", "assignment_id must identify your signed IP assignment")
		case errors.Is(err, ErrMissionNotFound):
			auth.WriteError(w, http.StatusNotFound, "mission_not_found", "geo mission is not available")
		case errors.Is(err, ErrMissionAlreadyFiled):
			auth.WriteError(w, http.StatusConflict, "mission_already_submitted", "you have already submitted proof for this mission")
		case errors.Is(err, ErrOutsideGeofence):
			auth.WriteError(w, http.StatusUnprocessableEntity, "outside_geofence", "current location is outside the mission geofence")
		default:
			auth.WriteError(w, http.StatusInternalServerError, "submission_error", "could not save geo proof and wallet credit")
		}
		return
	}
	auth.WriteJSON(w, http.StatusCreated, SubmitResponse{
		ProofUUID:      proofUUID,
		Status:         "ACCEPTED",
		DistanceMeters: distance,
		ProofSHA256:    audit.ProofSHA256,
		Payout:         transaction,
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

func parseCoordinate(value string, minimum, maximum float64) (float64, error) {
	if strings.TrimSpace(value) == "" {
		return 0, errors.New("coordinate is required")
	}
	coordinate, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(coordinate) || math.IsInf(coordinate, 0) || coordinate < minimum || coordinate > maximum {
		return 0, errors.New("coordinate is invalid")
	}
	return coordinate, nil
}

func validCoordinates(latitude, longitude float64) bool {
	return !math.IsNaN(latitude) && !math.IsInf(latitude, 0) &&
		!math.IsNaN(longitude) && !math.IsInf(longitude, 0) &&
		latitude >= -90 && latitude <= 90 && longitude >= -180 && longitude <= 180
}

func DistanceMeters(latitude1, longitude1, latitude2, longitude2 float64) float64 {
	lat1 := latitude1 * math.Pi / 180
	lat2 := latitude2 * math.Pi / 180
	deltaLat := (latitude2 - latitude1) * math.Pi / 180
	deltaLng := (longitude2 - longitude1) * math.Pi / 180
	a := math.Sin(deltaLat/2)*math.Sin(deltaLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(deltaLng/2)*math.Sin(deltaLng/2)
	a = math.Max(0, math.Min(1, a))
	return EarthRadiusMeters * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func DefaultMissions() []Mission {
	expiresAt := time.Date(2027, 12, 31, 23, 59, 59, 0, time.UTC)
	return []Mission{
		{
			MissionID: "f3a18555-20d1-411f-bf9e-6cb3045f0101", Category: "STOREFRONT",
			Title: "Market storefront verification", Description: "Verify the listed storefront sign and entrance; avoid capturing faces or license plates.",
			Latitude: 21.2514, Longitude: 81.6296, RadiusMeters: 120, PayoutINR: "25.00",
			ExpiresAt: expiresAt, PayoutPaise: 2500,
		},
		{
			MissionID: "f3a18555-20d1-411f-bf9e-6cb3045f0102", Category: "ROAD",
			Title: "Road condition verification", Description: "Capture the road surface and visible condition near the marked point.",
			Latitude: 21.2521, Longitude: 81.6303, RadiusMeters: 180, PayoutINR: "60.00",
			ExpiresAt: expiresAt, PayoutPaise: 6000,
		},
	}
}

func SortMissions(missions []Mission) {
	sort.Slice(missions, func(i, j int) bool {
		if missions[i].DistanceMeters == missions[j].DistanceMeters {
			return missions[i].PayoutINR < missions[j].PayoutINR
		}
		return missions[i].DistanceMeters < missions[j].DistanceMeters
	})
}
