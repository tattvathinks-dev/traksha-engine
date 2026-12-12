package memory

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/archive"
	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/compute"
	"github.com/tattvashila-labs/traksha-backend/internal/geo"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/legal"
	"github.com/tattvashila-labs/traksha-backend/internal/voice"
	"github.com/tattvashila-labs/traksha-backend/internal/wallet"
)

type Store struct {
	mu                 sync.RWMutex
	usersByID          map[string]auth.User
	userIDByPhoneHash  map[string]string
	userIDByDeviceHash map[string]string
	receipts           map[string]legal.Receipt
	transactions       map[string][]wallet.Transaction
	walletBalances     map[string]int64
	encryptionKey      []byte
	encryptedUPIVPAs   map[string][]byte
	voiceClips         map[string]voice.ClipRecord
	voiceAudioByClip   map[string][]byte
	voiceAuditsByUser  map[string][]voice.SubmissionAudit
	voiceAssignments   map[string]struct{}
	sandboxLogsByUser  map[string][]archive.SandboxStatusLog
	geoMissions        map[string]geo.Mission
	geoProofs          map[string]geo.ProofRecord
	geoProofAudits     map[string][]archive.GeoProofAudit
	geoAssignments     map[string]struct{}
	geoUserMissions    map[string]struct{}
	computeJobs        map[string]compute.Job
	computeProofs      map[string]compute.ProofRecord
	computeLogsByUser  map[string][]archive.SandboxStatusLog
	computeAssignments map[string]struct{}
	computeUserJobs    map[string]struct{}
}

func NewStore() *Store {
	store := &Store{
		usersByID:          make(map[string]auth.User),
		userIDByPhoneHash:  make(map[string]string),
		userIDByDeviceHash: make(map[string]string),
		receipts:           make(map[string]legal.Receipt),
		transactions:       make(map[string][]wallet.Transaction),
		walletBalances:     make(map[string]int64),
		encryptedUPIVPAs:   make(map[string][]byte),
		voiceClips:         make(map[string]voice.ClipRecord),
		voiceAudioByClip:   make(map[string][]byte),
		voiceAuditsByUser:  make(map[string][]voice.SubmissionAudit),
		voiceAssignments:   make(map[string]struct{}),
		sandboxLogsByUser:  make(map[string][]archive.SandboxStatusLog),
		geoMissions:        make(map[string]geo.Mission),
		geoProofs:          make(map[string]geo.ProofRecord),
		geoProofAudits:     make(map[string][]archive.GeoProofAudit),
		geoAssignments:     make(map[string]struct{}),
		geoUserMissions:    make(map[string]struct{}),
		computeJobs:        make(map[string]compute.Job),
		computeProofs:      make(map[string]compute.ProofRecord),
		computeLogsByUser:  make(map[string][]archive.SandboxStatusLog),
		computeAssignments: make(map[string]struct{}),
		computeUserJobs:    make(map[string]struct{}),
	}
	for _, mission := range geo.DefaultMissions() {
		store.geoMissions[strings.ToLower(mission.MissionID)] = mission
	}
	for _, job := range compute.DefaultJobs() {
		store.computeJobs[strings.ToLower(job.TaskID)] = job
	}
	return store
}

func (store *Store) FindOrCreateUser(ctx context.Context, phoneSHA256, deviceHardwareHash string, createdAt time.Time) (auth.User, error) {
	if err := ctx.Err(); err != nil {
		return auth.User{}, err
	}
	store.mu.Lock()
	defer store.mu.Unlock()

	phoneUserID := store.userIDByPhoneHash[phoneSHA256]
	deviceUserID := store.userIDByDeviceHash[deviceHardwareHash]
	if phoneUserID != "" || deviceUserID != "" {
		if phoneUserID == "" || deviceUserID == "" || phoneUserID != deviceUserID {
			return auth.User{}, auth.ErrIdentityConflict
		}
		return store.usersByID[phoneUserID], nil
	}

	userID, err := ids.NewUUID()
	if err != nil {
		return auth.User{}, err
	}
	user := auth.User{ID: userID, PhoneSHA256: phoneSHA256, DeviceHardwareHash: deviceHardwareHash, CreatedAt: createdAt.UTC()}
	store.usersByID[userID] = user
	store.userIDByPhoneHash[phoneSHA256] = userID
	store.userIDByDeviceHash[deviceHardwareHash] = userID
	return user, nil
}

func (store *Store) SaveReceipt(ctx context.Context, receipt legal.Receipt) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, exists := store.receipts[receipt.AssignmentID]; exists {
		return errors.New("legal receipt is immutable and already exists")
	}
	for _, existing := range store.receipts {
		if existing.SignedContractSHA256 == receipt.SignedContractSHA256 {
			return errors.New("legal receipt hash already exists")
		}
	}
	store.receipts[receipt.AssignmentID] = receipt
	return nil
}

func (store *Store) FindAssignment(ctx context.Context, userID, assignmentID string) (legal.Receipt, error) {
	if err := ctx.Err(); err != nil {
		return legal.Receipt{}, err
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	receipt, ok := store.receipts[strings.ToLower(assignmentID)]
	if !ok || !strings.EqualFold(receipt.UserID, userID) {
		return legal.Receipt{}, voice.ErrAssignmentNotFound
	}
	return receipt, nil
}

func (store *Store) SubmitVoiceClip(
	ctx context.Context,
	userID string,
	assignmentID string,
	clip voice.ClipRecord,
	audio []byte,
	audit voice.SubmissionAudit,
	payoutPaise int64,
) (wallet.Transaction, voice.SubmissionAudit, error) {
	if err := ctx.Err(); err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	if payoutPaise < 1500 || payoutPaise > 4000 {
		return wallet.Transaction{}, voice.SubmissionAudit{}, errors.New("voice prompt payout is outside the configured range")
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	transaction := wallet.Transaction{
		ID:           transactionID,
		UserID:       userID,
		EngineSource: "VOICE",
		AmountINR:    wallet.FormatINR(payoutPaise),
		AmountPaise:  payoutPaise,
		Status:       "CLEARED",
		CreatedAt:    clip.CreatedAt.UTC(),
		Entries: []wallet.Entry{
			{Account: "CLEARING:VOICE", Direction: "DEBIT", AmountINR: wallet.FormatINR(payoutPaise), AmountPaise: payoutPaise},
			{Account: "USER:" + userID, Direction: "CREDIT", AmountINR: wallet.FormatINR(payoutPaise), AmountPaise: payoutPaise},
		},
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return wallet.Transaction{}, voice.SubmissionAudit{}, err
	}
	receipt, ok := store.receipts[strings.ToLower(assignmentID)]
	if !ok || !strings.EqualFold(receipt.UserID, userID) {
		return wallet.Transaction{}, voice.SubmissionAudit{}, voice.ErrAssignmentNotFound
	}
	assignmentKey := strings.ToLower(userID) + ":" + strings.ToLower(assignmentID)
	if _, exists := store.voiceAssignments[assignmentKey]; exists {
		return wallet.Transaction{}, voice.SubmissionAudit{}, voice.ErrAlreadySubmitted
	}
	if _, exists := store.voiceClips[clip.ClipUUID]; exists {
		return wallet.Transaction{}, voice.SubmissionAudit{}, errors.New("voice clip UUID already exists")
	}
	if store.walletBalances[userID] > math.MaxInt64-payoutPaise {
		return wallet.Transaction{}, voice.SubmissionAudit{}, errors.New("wallet balance overflow")
	}

	audit.UserID = userID
	audit.PayoutTransactionID = transaction.ID
	audit.PayoutINR = wallet.FormatINR(payoutPaise)
	store.voiceClips[clip.ClipUUID] = clip
	store.voiceAudioByClip[clip.ClipUUID] = append([]byte(nil), audio...)
	store.voiceAuditsByUser[userID] = append(store.voiceAuditsByUser[userID], audit)
	store.voiceAssignments[assignmentKey] = struct{}{}
	store.transactions[userID] = append(store.transactions[userID], transaction)
	store.walletBalances[userID] += payoutPaise
	return transaction, audit, nil
}

func (store *Store) VoiceClipAudio(clipUUID string) ([]byte, bool) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	audio, ok := store.voiceAudioByClip[clipUUID]
	return append([]byte(nil), audio...), ok
}

func (store *Store) ListNearby(ctx context.Context, latitude, longitude float64) ([]geo.Mission, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	store.mu.RLock()
	defer store.mu.RUnlock()

	missions := make([]geo.Mission, 0)
	for _, mission := range store.geoMissions {
		if !mission.ExpiresAt.After(now) || mission.RadiusMeters < 1 || mission.RadiusMeters > geo.MaxMissionRadiusM {
			continue
		}
		distance := geo.DistanceMeters(mission.Latitude, mission.Longitude, latitude, longitude)
		if distance <= float64(mission.RadiusMeters) {
			mission.DistanceMeters = distance
			missions = append(missions, mission)
		}
	}
	geo.SortMissions(missions)
	return missions, nil
}

func (store *Store) FindMission(ctx context.Context, missionID string) (geo.Mission, error) {
	if err := ctx.Err(); err != nil {
		return geo.Mission{}, err
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	mission, ok := store.geoMissions[strings.ToLower(missionID)]
	if !ok {
		return geo.Mission{}, geo.ErrMissionNotFound
	}
	return mission, nil
}

func (store *Store) ListAvailableJobs(ctx context.Context, userID string) ([]compute.Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	store.mu.RLock()
	defer store.mu.RUnlock()

	jobs := make([]compute.Job, 0)
	for _, job := range store.computeJobs {
		userJobKey := strings.ToLower(userID) + ":" + strings.ToLower(job.TaskID)
		if !job.ExpiresAt.After(now) {
			continue
		}
		if _, completed := store.computeUserJobs[userJobKey]; completed {
			continue
		}
		jobs = append(jobs, job)
	}
	compute.SortJobs(jobs)
	return jobs, nil
}

func (store *Store) SubmitComputeJob(
	ctx context.Context,
	userID, assignmentID string,
	taskID, outputSHA256 string,
	isCharging bool,
	batteryPct, thermalStatus int,
	deviceTempC float64,
	createdAt time.Time,
) (wallet.Transaction, archive.SandboxStatusLog, error) {
	if err := ctx.Err(); err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	proofUUID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, err
	}
	receipt, ok := store.receipts[strings.ToLower(assignmentID)]
	if !ok || !strings.EqualFold(receipt.UserID, userID) {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrAssignmentNotFound
	}
	job, ok := store.computeJobs[strings.ToLower(taskID)]
	if !ok || !job.ExpiresAt.After(createdAt) {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrJobNotFound
	}
	if !compute.ValidateDeviceState(isCharging, batteryPct, thermalStatus, deviceTempC) {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrUnsafeDevice
	}
	if !compute.ValidateOutput(job, outputSHA256) {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrOutputMismatch
	}
	if job.PayoutPaise < compute.MinPayoutPaise || job.PayoutPaise > compute.MaxPayoutPaise {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, errors.New("compute job payout is outside the configured range")
	}
	assignmentKey := strings.ToLower(assignmentID)
	userJobKey := strings.ToLower(userID) + ":" + strings.ToLower(job.TaskID)
	_, assignmentUsed := store.computeAssignments[assignmentKey]
	_, userJobCompleted := store.computeUserJobs[userJobKey]
	if assignmentUsed || userJobCompleted {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, compute.ErrJobAlreadyDone
	}
	if store.walletBalances[userID] > math.MaxInt64-job.PayoutPaise {
		return wallet.Transaction{}, archive.SandboxStatusLog{}, errors.New("wallet balance overflow")
	}

	payout := wallet.FormatINR(job.PayoutPaise)
	transaction := wallet.Transaction{
		ID:           transactionID,
		UserID:       userID,
		EngineSource: "COMPUTE",
		AmountINR:    payout,
		AmountPaise:  job.PayoutPaise,
		Status:       "CLEARED",
		CreatedAt:    createdAt.UTC(),
		Entries: []wallet.Entry{
			{Account: "CLEARING:COMPUTE", Direction: "DEBIT", AmountINR: payout, AmountPaise: job.PayoutPaise},
			{Account: "USER:" + userID, Direction: "CREDIT", AmountINR: payout, AmountPaise: job.PayoutPaise},
		},
	}
	proof := compute.ProofRecord{
		ProofUUID:        proofUUID,
		TaskID:           job.TaskID,
		WasmBinarySHA256: job.WasmBinarySHA256,
		OutputSHA256:     outputSHA256,
		ConsensusStatus:  "VERIFIED",
		CreatedAt:        createdAt.UTC(),
	}
	logEntry := archive.SandboxStatusLog{
		UserID:              userID,
		AssignmentID:        assignmentID,
		ProofUUID:           proofUUID,
		TaskID:              job.TaskID,
		WasmBinarySHA256:    job.WasmBinarySHA256,
		OutputSHA256:        outputSHA256,
		PayoutTransactionID: transaction.ID,
		PayoutINR:           payout,
		ConsensusStatus:     "VERIFIED",
		CreatedAt:           createdAt.UTC(),
	}
	store.computeProofs[proofUUID] = proof
	store.computeLogsByUser[userID] = append(store.computeLogsByUser[userID], logEntry)
	store.computeAssignments[assignmentKey] = struct{}{}
	store.computeUserJobs[userJobKey] = struct{}{}
	store.transactions[userID] = append(store.transactions[userID], transaction)
	store.walletBalances[userID] += job.PayoutPaise
	return transaction, logEntry, nil
}

func (store *Store) SubmitGeoProof(
	ctx context.Context,
	userID, assignmentID string,
	latitude, longitude float64,
	proof geo.ProofRecord,
) (wallet.Transaction, archive.GeoProofAudit, error) {
	if err := ctx.Err(); err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return wallet.Transaction{}, archive.GeoProofAudit{}, err
	}
	receipt, ok := store.receipts[strings.ToLower(assignmentID)]
	if !ok || !strings.EqualFold(receipt.UserID, userID) {
		return wallet.Transaction{}, archive.GeoProofAudit{}, geo.ErrAssignmentNotFound
	}
	mission, ok := store.geoMissions[strings.ToLower(proof.MissionID)]
	if !ok || !mission.ExpiresAt.After(proof.CreatedAt) {
		return wallet.Transaction{}, archive.GeoProofAudit{}, geo.ErrMissionNotFound
	}
	if mission.PayoutPaise < geo.MinPayoutPaise || mission.PayoutPaise > geo.MaxPayoutPaise {
		return wallet.Transaction{}, archive.GeoProofAudit{}, errors.New("geo mission payout is outside the configured range")
	}
	distance := geo.DistanceMeters(mission.Latitude, mission.Longitude, latitude, longitude)
	if math.IsNaN(distance) || math.IsInf(distance, 0) || distance > float64(mission.RadiusMeters) {
		return wallet.Transaction{}, archive.GeoProofAudit{}, geo.ErrOutsideGeofence
	}
	imageDigest, imageErr := hex.DecodeString(proof.ImageSHA256)
	proofDigest, proofErr := hex.DecodeString(proof.ProofSHA256)
	if !proof.PIIBlurred || len(imageDigest) != 32 || imageErr != nil ||
		len(proofDigest) != 32 || proofErr != nil || !ids.IsUUID(proof.ProofUUID) {
		return wallet.Transaction{}, archive.GeoProofAudit{}, errors.New("geo proof record is invalid")
	}
	assignmentKey := strings.ToLower(assignmentID)
	missionKey := strings.ToLower(userID) + ":" + strings.ToLower(proof.MissionID)
	_, assignmentUsed := store.geoAssignments[assignmentKey]
	_, missionAlreadyFiled := store.geoUserMissions[missionKey]
	if assignmentUsed || missionAlreadyFiled {
		return wallet.Transaction{}, archive.GeoProofAudit{}, geo.ErrMissionAlreadyFiled
	}
	if _, exists := store.geoProofs[proof.ProofUUID]; exists {
		return wallet.Transaction{}, archive.GeoProofAudit{}, errors.New("geo proof UUID already exists")
	}
	if store.walletBalances[userID] > math.MaxInt64-mission.PayoutPaise {
		return wallet.Transaction{}, archive.GeoProofAudit{}, errors.New("wallet balance overflow")
	}

	payout := wallet.FormatINR(mission.PayoutPaise)
	transaction := wallet.Transaction{
		ID:           transactionID,
		UserID:       userID,
		EngineSource: "GEO",
		AmountINR:    payout,
		AmountPaise:  mission.PayoutPaise,
		Status:       "CLEARED",
		CreatedAt:    proof.CreatedAt.UTC(),
		Entries: []wallet.Entry{
			{Account: "CLEARING:GEO", Direction: "DEBIT", AmountINR: payout, AmountPaise: mission.PayoutPaise},
			{Account: "USER:" + userID, Direction: "CREDIT", AmountINR: payout, AmountPaise: mission.PayoutPaise},
		},
	}
	audit := archive.GeoProofAudit{
		UserID:              userID,
		AssignmentID:        assignmentID,
		MissionID:           proof.MissionID,
		ProofUUID:           proof.ProofUUID,
		ImageSHA256:         proof.ImageSHA256,
		ProofSHA256:         proof.ProofSHA256,
		PayoutTransactionID: transaction.ID,
		PayoutINR:           payout,
		SubmittedAt:         proof.CreatedAt.UTC(),
	}
	store.geoProofs[proof.ProofUUID] = proof
	store.geoProofAudits[userID] = append(store.geoProofAudits[userID], audit)
	store.geoAssignments[assignmentKey] = struct{}{}
	store.geoUserMissions[missionKey] = struct{}{}
	store.transactions[userID] = append(store.transactions[userID], transaction)
	store.walletBalances[userID] += mission.PayoutPaise
	return transaction, audit, nil
}

func (store *Store) ListFeed(ctx context.Context, userID string) (archive.Feed, error) {
	if err := ctx.Err(); err != nil {
		return archive.Feed{}, err
	}
	store.mu.RLock()
	defer store.mu.RUnlock()

	feed := archive.Feed{
		UserID:            userID,
		IPAssignments:     make([]legal.Receipt, 0),
		VoiceSubmissions:  append([]voice.SubmissionAudit{}, store.voiceAuditsByUser[userID]...),
		GeoProofs:         append([]archive.GeoProofAudit{}, store.geoProofAudits[userID]...),
		SandboxStatusLogs: append([]archive.SandboxStatusLog{}, store.sandboxLogsByUser[userID]...),
	}
	feed.SandboxStatusLogs = append(feed.SandboxStatusLogs, store.computeLogsByUser[userID]...)
	for _, receipt := range store.receipts {
		if strings.EqualFold(receipt.UserID, userID) {
			feed.IPAssignments = append(feed.IPAssignments, receipt)
		}
	}
	sort.Slice(feed.IPAssignments, func(i, j int) bool {
		return feed.IPAssignments[i].CreatedAt.After(feed.IPAssignments[j].CreatedAt)
	})
	voice.SortAudits(feed.VoiceSubmissions)
	sort.Slice(feed.GeoProofs, func(i, j int) bool {
		return feed.GeoProofs[i].SubmittedAt.After(feed.GeoProofs[j].SubmittedAt)
	})
	sort.Slice(feed.SandboxStatusLogs, func(i, j int) bool {
		return feed.SandboxStatusLogs[i].CreatedAt.After(feed.SandboxStatusLogs[j].CreatedAt)
	})
	return feed, nil
}

func (store *Store) Credit(ctx context.Context, userID, engineSource string, amountPaise int64, createdAt time.Time) (wallet.Transaction, error) {
	if err := ctx.Err(); err != nil {
		return wallet.Transaction{}, err
	}
	if amountPaise <= 0 || amountPaise > 9999999999 {
		return wallet.Transaction{}, errors.New("credit amount is outside the supported range")
	}
	if engineSource != "GEO" && engineSource != "VOICE" && engineSource != "COMPUTE" {
		return wallet.Transaction{}, errors.New("unsupported wallet credit source")
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.Transaction{}, err
	}
	transaction := wallet.Transaction{
		ID:           transactionID,
		UserID:       userID,
		EngineSource: engineSource,
		AmountINR:    wallet.FormatINR(amountPaise),
		AmountPaise:  amountPaise,
		Status:       "CLEARED",
		CreatedAt:    createdAt.UTC(),
		Entries: []wallet.Entry{
			{Account: "CLEARING:" + engineSource, Direction: "DEBIT", AmountINR: wallet.FormatINR(amountPaise), AmountPaise: amountPaise},
			{Account: "USER:" + userID, Direction: "CREDIT", AmountINR: wallet.FormatINR(amountPaise), AmountPaise: amountPaise},
		},
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.walletBalances[userID] > math.MaxInt64-amountPaise {
		return wallet.Transaction{}, errors.New("wallet balance overflow")
	}
	store.transactions[userID] = append(store.transactions[userID], transaction)
	store.walletBalances[userID] += amountPaise
	return transaction, nil
}

func (store *Store) RequestPayout(
	ctx context.Context,
	userID string,
	amountPaise int64,
	upiID, status string,
	createdAt time.Time,
) (wallet.PayoutReceipt, error) {
	if err := ctx.Err(); err != nil {
		return wallet.PayoutReceipt{}, err
	}
	if amountPaise < wallet.MinimumPayoutPaise || amountPaise > 9999999999 {
		return wallet.PayoutReceipt{}, errors.New("payout must meet the INR 5.00 minimum and supported maximum")
	}
	if status != "PROCESSING" && status != "CLEARED" {
		return wallet.PayoutReceipt{}, errors.New("payout status must be PROCESSING or CLEARED")
	}
	transactionID, err := ids.NewUUID()
	if err != nil {
		return wallet.PayoutReceipt{}, err
	}
	createdAt = createdAt.UTC()
	utrReference := ""
	if status == "CLEARED" {
		utrReference = "MOCK-" + strings.ReplaceAll(transactionID, "-", "")
	}
	payout := wallet.FormatINR(amountPaise)
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return wallet.PayoutReceipt{}, err
	}
	if store.walletBalances[userID] < amountPaise {
		return wallet.PayoutReceipt{}, wallet.ErrInsufficientFunds
	}
	encryptedVPA, err := store.encryptUPIVPA(upiID)
	if err != nil {
		return wallet.PayoutReceipt{}, err
	}
	transaction := wallet.Transaction{
		ID: transactionID, UserID: userID, EngineSource: "PAYOUT",
		AmountINR: payout, AmountPaise: amountPaise, Status: status, CreatedAt: createdAt,
		UTRReference: utrReference, UPIIDMasked: wallet.MaskUPIID(upiID),
		UPIEncrypted: append([]byte(nil), encryptedVPA...),
		Entries: []wallet.Entry{
			{Account: "USER:" + userID, Direction: "DEBIT", AmountINR: payout, AmountPaise: amountPaise},
			{Account: "CLEARING:UPI_PAYOUT", Direction: "CREDIT", AmountINR: payout, AmountPaise: amountPaise},
		},
	}
	store.transactions[userID] = append(store.transactions[userID], transaction)
	store.walletBalances[userID] -= amountPaise
	store.encryptedUPIVPAs[userID] = encryptedVPA
	return wallet.PayoutReceipt{
		PayoutID:            transaction.ID,
		UTRReference:        transaction.UTRReference,
		Status:              transaction.Status,
		AmountINR:           transaction.AmountINR,
		AmountPaise:         transaction.AmountPaise,
		UPIIDMasked:         transaction.UPIIDMasked,
		RemainingBalanceINR: wallet.FormatINR(store.walletBalances[userID]),
		CreatedAt:           transaction.CreatedAt,
	}, nil
}

func (store *Store) ListLedger(ctx context.Context, userID string) ([]wallet.Transaction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	transactions := store.transactions[userID]
	result := make([]wallet.Transaction, len(transactions))
	copy(result, transactions)
	return result, nil
}

func (store *Store) WalletBalance(userID string) int64 {
	store.mu.RLock()
	defer store.mu.RUnlock()
	return store.walletBalances[userID]
}

func (store *Store) EncryptedUPIVPA(userID string) []byte {
	store.mu.RLock()
	defer store.mu.RUnlock()
	return append([]byte(nil), store.encryptedUPIVPAs[userID]...)
}

func (store *Store) encryptUPIVPA(vpa string) ([]byte, error) {
	if len(store.encryptionKey) == 0 {
		store.encryptionKey = make([]byte, 32)
		if _, err := rand.Read(store.encryptionKey); err != nil {
			store.encryptionKey = nil
			return nil, fmt.Errorf("generate in-memory UPI encryption key: %w", err)
		}
	}
	block, err := aes.NewCipher(store.encryptionKey)
	if err != nil {
		return nil, fmt.Errorf("create UPI encryptor: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create UPI encryptor: %w", err)
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate UPI encryption nonce: %w", err)
	}
	return append(nonce, aead.Seal(nil, nonce, []byte(vpa), nil)...), nil
}

func (store *Store) ValidateJournal() error {
	store.mu.RLock()
	defer store.mu.RUnlock()
	for userID, transactions := range store.transactions {
		for _, transaction := range transactions {
			if len(transaction.Entries) != 2 ||
				transaction.Entries[0].AmountPaise != transaction.Entries[1].AmountPaise ||
				transaction.Entries[0].AmountPaise <= 0 ||
				transaction.Entries[0].Direction == transaction.Entries[1].Direction ||
				(transaction.Entries[0].Direction != "DEBIT" && transaction.Entries[0].Direction != "CREDIT") ||
				(transaction.Entries[1].Direction != "DEBIT" && transaction.Entries[1].Direction != "CREDIT") {
				return fmt.Errorf("unbalanced journal transaction for user %s", userID)
			}
		}
	}
	return nil
}
