package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/archive"
	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/compute"
	"github.com/tattvashila-labs/traksha-backend/internal/geo"
	"github.com/tattvashila-labs/traksha-backend/internal/legal"
	"github.com/tattvashila-labs/traksha-backend/internal/memory"
	"github.com/tattvashila-labs/traksha-backend/internal/postgres"
	"github.com/tattvashila-labs/traksha-backend/internal/voice"
	"github.com/tattvashila-labs/traksha-backend/internal/wallet"
)

type HealthResponse struct {
	Service   string `json:"service"`
	Company   string `json:"company"`
	Status    string `json:"status"`
	VaultMode string `json:"vault_mode"`
	Timestamp string `json:"timestamp"`
}

type repository interface {
	auth.Repository
	legal.Repository
	wallet.Repository
	archive.Repository
	geo.Repository
	compute.Repository
	voice.Repository
}

func main() {
	signingKey, err := sessionSigningKey()
	if err != nil {
		log.Fatal(err)
	}
	sessions, err := auth.NewSessionManager(signingKey, time.Now)
	if err != nil {
		log.Fatal(err)
	}

	vaultAURL := strings.TrimSpace(os.Getenv("VAULT_A_DATABASE_URL"))
	vaultBURL := strings.TrimSpace(os.Getenv("VAULT_B_DATABASE_URL"))
	var store repository
	vaultMode := "IN_MEMORY_FALLBACK"
	switch {
	case vaultAURL == "" && vaultBURL == "":
		store = memory.NewStore()
	case vaultAURL == "" || vaultBURL == "":
		log.Fatal("VAULT_A_DATABASE_URL and VAULT_B_DATABASE_URL must either both be set or both be unset")
	default:
		postgresStore, err := postgres.NewStore(context.Background(), vaultAURL, vaultBURL)
		if err != nil {
			log.Fatalf("initialize PostgreSQL split-vault store: %v", err)
		}
		store = postgresStore
		vaultMode = "POSTGRES_SPLIT_VAULT"
		defer func() {
			if err := postgresStore.Close(); err != nil {
				log.Printf("close PostgreSQL split-vault store: %v", err)
			}
		}()
	}
	environment := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	mockOTP := environment == "" || environment == "development" || environment == "local"

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(HealthResponse{
			Service:   "Traksha Core API Gateway",
			Company:   "Tattvashila Labs",
			Status:    "ONLINE",
			VaultMode: vaultMode,
			Timestamp: time.Now().UTC().Format(time.RFC3339),
		})
	})
	auth.NewHandler(store, sessions, mockOTP, time.Now).Register(mux)
	legal.NewHandler(store, sessions, time.Now).Register(mux)
	wallet.NewHandler(store, sessions, mockOTP, time.Now).Register(mux)
	archive.NewHandler(store, sessions).Register(mux)
	geo.NewHandler(store, sessions, time.Now).Register(mux)
	compute.NewHandler(store, sessions, time.Now).Register(mux)

	var qualityVerifier voice.QualityVerifier = voice.UnavailableQualityVerifier{}
	if mockOTP {
		qualityVerifier = voice.DevelopmentQualityVerifier{}
	}
	voice.NewHandler(store, sessions, qualityVerifier, time.Now).Register(mux)

	log.Println("Traksha Core Gateway running on http://localhost:8080")
	if err := http.ListenAndServe("127.0.0.1:8080", mux); err != nil {
		log.Fatal(err)
	}
}

func sessionSigningKey() ([]byte, error) {
	if key := os.Getenv("SESSION_SIGNING_KEY"); key != "" {
		return []byte(key), nil
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") {
		return nil, errors.New("SESSION_SIGNING_KEY must be configured in production")
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	log.Println("SESSION_SIGNING_KEY is unset; using an ephemeral development key")
	return key, nil
}
