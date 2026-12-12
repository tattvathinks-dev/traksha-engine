package wallet_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/auth"
	"github.com/tattvashila-labs/traksha-backend/internal/ids"
	"github.com/tattvashila-labs/traksha-backend/internal/memory"
	"github.com/tattvashila-labs/traksha-backend/internal/wallet"
)

func TestWithdrawToUPIRecordsDoubleEntryAndRemainingBalance(t *testing.T) {
	store, userID, call := newWalletServer(t, true)
	credit := call("/v1/wallet/credit", `{"engine_source":"GEO","amount_inr":30.00}`)
	if credit.Code != http.StatusCreated {
		t.Fatalf("credit status = %d, body = %s", credit.Code, credit.Body.String())
	}

	response := call("/v1/wallet/withdraw", `{"amount_paise":500,"upi_id":"user@bank"}`)
	if response.Code != http.StatusAccepted {
		t.Fatalf("withdraw status = %d, body = %s", response.Code, response.Body.String())
	}
	var receipt wallet.PayoutReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.PayoutID == "" || !strings.HasPrefix(receipt.UTRReference, "MOCK-") ||
		receipt.Status != "CLEARED" || receipt.AmountPaise != 500 ||
		receipt.RemainingBalanceINR != "25.00" || receipt.UPIIDMasked != "u***@bank" {
		t.Fatalf("unexpected payout receipt: %+v", receipt)
	}
	if got := store.WalletBalance(userID); got != 2500 {
		t.Fatalf("remaining wallet balance = %d paise, expected 2500", got)
	}

	ledger, err := store.ListLedger(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	payout := ledger[len(ledger)-1]
	if payout.EngineSource != "PAYOUT" || payout.Status != "CLEARED" ||
		len(payout.Entries) != 2 ||
		payout.Entries[0].Account != "USER:"+userID ||
		payout.Entries[0].Direction != "DEBIT" ||
		payout.Entries[1].Account != "CLEARING:UPI_PAYOUT" ||
		payout.Entries[1].Direction != "CREDIT" {
		t.Fatalf("unexpected payout ledger transaction: %+v", payout)
	}
	if encryptedVPA := store.EncryptedUPIVPA(userID); len(encryptedVPA) == 0 || bytes.Contains(encryptedVPA, []byte("user@bank")) {
		t.Fatal("UPI destination was not retained as ciphertext")
	}
	if err := store.ValidateJournal(); err != nil {
		t.Fatalf("journal is not balanced: %v", err)
	}
}

func TestWithdrawRejectsInsufficientBalance(t *testing.T) {
	store, userID, call := newWalletServer(t, true)
	response := call("/v1/wallet/withdraw", `{"amount_paise":500,"upi_id":"user@bank"}`)
	if response.Code != http.StatusConflict {
		t.Fatalf("insufficient-balance status = %d, body = %s", response.Code, response.Body.String())
	}
	if got := store.WalletBalance(userID); got != 0 {
		t.Fatalf("balance changed after rejected payout: %d paise", got)
	}
	ledger, err := store.ListLedger(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger) != 0 {
		t.Fatalf("rejected payout created ledger records: %d", len(ledger))
	}
}

func TestWithdrawRejectsAmountBelowMinimum(t *testing.T) {
	store, userID, call := newWalletServer(t, true)
	credit := call("/v1/wallet/credit", `{"engine_source":"GEO","amount_inr":30.00}`)
	if credit.Code != http.StatusCreated {
		t.Fatalf("credit status = %d, body = %s", credit.Code, credit.Body.String())
	}

	response := call("/v1/wallet/withdraw", `{"amount_paise":499,"upi_id":"user@bank"}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("below-minimum status = %d, body = %s", response.Code, response.Body.String())
	}
	if got := store.WalletBalance(userID); got != 3000 {
		t.Fatalf("balance changed after below-minimum rejection: %d paise", got)
	}
}

func TestLegacyPayoutRouteAcceptsAmountINR(t *testing.T) {
	store, userID, call := newWalletServer(t, true)
	credit := call("/v1/wallet/credit", `{"engine_source":"GEO","amount_inr":30.00}`)
	if credit.Code != http.StatusCreated {
		t.Fatalf("credit status = %d, body = %s", credit.Code, credit.Body.String())
	}

	response := call("/v1/wallet/payout/upi", `{"amount_inr":5.00,"upi_vpa":"user@bank"}`)
	if response.Code != http.StatusAccepted {
		t.Fatalf("legacy payout status = %d, body = %s", response.Code, response.Body.String())
	}
	if got := store.WalletBalance(userID); got != 2500 {
		t.Fatalf("remaining wallet balance = %d paise, expected 2500", got)
	}
}

func TestWithdrawUsesProcessingStatusOutsideMockMode(t *testing.T) {
	store, userID, call := newWalletServer(t, false)
	if _, err := store.Credit(context.Background(), userID, "GEO", 1000, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	response := call("/v1/wallet/withdraw", `{"amount_inr":5.00,"upi_id":"user@bank"}`)
	if response.Code != http.StatusAccepted {
		t.Fatalf("withdraw status = %d, body = %s", response.Code, response.Body.String())
	}
	var receipt wallet.PayoutReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "PROCESSING" || receipt.UTRReference != "" ||
		receipt.RemainingBalanceINR != "5.00" {
		t.Fatalf("unexpected production payout receipt: %+v", receipt)
	}
}

func TestConcurrentWithdrawalsCannotOverdrawMemoryWallet(t *testing.T) {
	store, userID, _ := newWalletServer(t, false)
	now := time.Now().UTC()
	if _, err := store.Credit(context.Background(), userID, "GEO", 500, now); err != nil {
		t.Fatal(err)
	}

	errs := make(chan error, 2)
	var wait sync.WaitGroup
	for index := 0; index < 2; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, err := store.RequestPayout(
				context.Background(), userID, 500, "user@bank", "PROCESSING", now,
			)
			errs <- err
		}()
	}
	wait.Wait()
	close(errs)

	successes := 0
	insufficient := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, wallet.ErrInsufficientFunds):
			insufficient++
		default:
			t.Fatalf("unexpected withdrawal result: %v", err)
		}
	}
	if successes != 1 || insufficient != 1 || store.WalletBalance(userID) != 0 {
		t.Fatalf("withdrawal results: successes=%d insufficient=%d balance=%d",
			successes, insufficient, store.WalletBalance(userID))
	}
}

func newWalletServer(t *testing.T, mockMode bool) (*memory.Store, string, func(string, string) *httptest.ResponseRecorder) {
	t.Helper()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	sessions, err := auth.NewSessionManager(bytes.Repeat([]byte{4}, 32), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	userID, err := ids.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := sessions.Issue(userID, now)
	if err != nil {
		t.Fatal(err)
	}
	store := memory.NewStore()
	mux := http.NewServeMux()
	wallet.NewHandler(store, sessions, mockMode, func() time.Time { return now }).Register(mux)
	call := func(path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response
	}
	return store, userID, call
}
