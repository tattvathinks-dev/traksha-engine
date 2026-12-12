package wallet

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tattvashila-labs/traksha-backend/internal/auth"
)

const MinimumPayoutPaise int64 = 500
const maximumTransactionPaise int64 = 9999999999

var vpaPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{2,128}@[A-Za-z0-9]{2,64}$`)

type Entry struct {
	Account     string `json:"account"`
	Direction   string `json:"direction"`
	AmountINR   string `json:"amount_inr"`
	AmountPaise int64  `json:"amount_paise"`
}

type Transaction struct {
	ID           string    `json:"txn_id"`
	UserID       string    `json:"user_id"`
	EngineSource string    `json:"engine_source"`
	AmountINR    string    `json:"amount_inr"`
	AmountPaise  int64     `json:"amount_paise"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	Entries      []Entry   `json:"entries"`
	UTRReference string    `json:"utr_reference,omitempty"`
	UPIIDMasked  string    `json:"upi_id_masked,omitempty"`
	UPIEncrypted []byte    `json:"-"`
}

type PayoutReceipt struct {
	PayoutID            string    `json:"payout_id"`
	UTRReference        string    `json:"utr_reference"`
	Status              string    `json:"status"`
	AmountINR           string    `json:"amount_inr"`
	AmountPaise         int64     `json:"amount_paise"`
	UPIIDMasked         string    `json:"upi_id_masked"`
	RemainingBalanceINR string    `json:"remaining_balance_inr"`
	CreatedAt           time.Time `json:"created_at"`
}

type Repository interface {
	Credit(ctx context.Context, userID, engineSource string, amountPaise int64, createdAt time.Time) (Transaction, error)
	// Implementations persist the UPI VPA only in encrypted form.
	RequestPayout(ctx context.Context, userID string, amountPaise int64, upiID, status string, createdAt time.Time) (PayoutReceipt, error)
	ListLedger(ctx context.Context, userID string) ([]Transaction, error)
}

type Handler struct {
	repository     Repository
	sessions       auth.SessionVerifier
	allowDevCredit bool
	now            func() time.Time
}

func NewHandler(repository Repository, sessions auth.SessionVerifier, allowDevCredit bool, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}
	return &Handler{repository: repository, sessions: sessions, allowDevCredit: allowDevCredit, now: now}
}

func (handler *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/wallet/ledger", handler.getLedger)
	mux.HandleFunc("POST /v1/wallet/withdraw", handler.withdraw)
	mux.HandleFunc("POST /v1/wallet/payout/upi", handler.withdraw)
	mux.HandleFunc("POST /v1/wallet/credit", handler.credit)
}

func (handler *Handler) getLedger(w http.ResponseWriter, r *http.Request) {
	session, ok := handler.authenticate(w, r)
	if !ok {
		return
	}
	if requestedUser := r.URL.Query().Get("user_id"); requestedUser != "" && requestedUser != session.UserID {
		auth.WriteError(w, http.StatusForbidden, "forbidden", "ledger is available only to the authenticated user")
		return
	}
	transactions, err := handler.repository.ListLedger(r.Context(), session.UserID)
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "ledger_error", "could not retrieve wallet ledger")
		return
	}
	sort.Slice(transactions, func(i, j int) bool {
		return transactions[i].CreatedAt.After(transactions[j].CreatedAt)
	})
	auth.WriteJSON(w, http.StatusOK, map[string]any{"user_id": session.UserID, "ledger": transactions})
}

func (handler *Handler) credit(w http.ResponseWriter, r *http.Request) {
	if !handler.allowDevCredit {
		auth.WriteError(w, http.StatusNotFound, "not_found", "wallet credits are not enabled")
		return
	}
	session, ok := handler.authenticate(w, r)
	if !ok {
		return
	}
	var request struct {
		EngineSource string     `json:"engine_source"`
		AmountINR    jsonNumber `json:"amount_inr"`
	}
	if err := auth.DecodeJSON(w, r, &request); err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	amount, err := parseAmount(request.AmountINR.String())
	if err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_amount", err.Error())
		return
	}
	source := strings.ToUpper(strings.TrimSpace(request.EngineSource))
	if source != "GEO" && source != "VOICE" && source != "COMPUTE" {
		auth.WriteError(w, http.StatusBadRequest, "invalid_engine_source", "engine_source must be GEO, VOICE, or COMPUTE")
		return
	}
	transaction, err := handler.repository.Credit(r.Context(), session.UserID, source, amount, handler.now().UTC())
	if err != nil {
		auth.WriteError(w, http.StatusInternalServerError, "credit_error", "could not post wallet credit")
		return
	}
	auth.WriteJSON(w, http.StatusCreated, transaction)
}

func (handler *Handler) withdraw(w http.ResponseWriter, r *http.Request) {
	session, ok := handler.authenticate(w, r)
	if !ok {
		return
	}
	var request struct {
		AmountINR   jsonNumber `json:"amount_inr"`
		AmountPaise jsonNumber `json:"amount_paise"`
		UPIID       string     `json:"upi_id"`
		UPIVPA      string     `json:"upi_vpa"`
	}
	if err := auth.DecodeJSON(w, r, &request); err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	inrAmount := request.AmountINR.String()
	paiseAmount := request.AmountPaise.String()
	if (inrAmount == "") == (paiseAmount == "") {
		auth.WriteError(w, http.StatusBadRequest, "invalid_amount", "provide exactly one of amount_paise or amount_inr")
		return
	}
	var (
		amount int64
		err    error
	)
	if paiseAmount != "" {
		amount, err = parsePaise(paiseAmount)
	} else {
		amount, err = parseAmount(inrAmount)
	}
	if err != nil {
		auth.WriteError(w, http.StatusBadRequest, "invalid_amount", err.Error())
		return
	}
	if amount < MinimumPayoutPaise {
		auth.WriteError(w, http.StatusBadRequest, "below_minimum_payout", "minimum withdrawal is INR 5.00")
		return
	}
	upiID := strings.TrimSpace(request.UPIID)
	legacyVPA := strings.TrimSpace(request.UPIVPA)
	if upiID != "" && legacyVPA != "" && upiID != legacyVPA {
		auth.WriteError(w, http.StatusBadRequest, "invalid_upi_id", "upi_id and upi_vpa must match when both are provided")
		return
	}
	if upiID == "" {
		upiID = legacyVPA
	}
	if !vpaPattern.MatchString(upiID) {
		auth.WriteError(w, http.StatusBadRequest, "invalid_upi_id", "upi_id is invalid")
		return
	}
	status := "PROCESSING"
	if handler.allowDevCredit {
		status = "CLEARED"
	}
	receipt, err := handler.repository.RequestPayout(
		r.Context(), session.UserID, amount, upiID, status, handler.now().UTC(),
	)
	if err != nil {
		if errors.Is(err, ErrInsufficientFunds) {
			auth.WriteError(w, http.StatusConflict, "insufficient_funds", "wallet balance is insufficient")
			return
		}
		auth.WriteError(w, http.StatusInternalServerError, "payout_error", "could not create payout request")
		return
	}
	auth.WriteJSON(w, http.StatusAccepted, receipt)
}

func (handler *Handler) authenticate(w http.ResponseWriter, r *http.Request) (auth.Session, bool) {
	session, err := handler.sessions.Verify(auth.BearerToken(r))
	if err != nil {
		auth.WriteError(w, http.StatusUnauthorized, "unauthorized", "a valid session token is required")
		return auth.Session{}, false
	}
	return session, true
}

type jsonNumber string

func (number *jsonNumber) UnmarshalJSON(value []byte) error {
	*number = jsonNumber(value)
	return nil
}

func (number jsonNumber) String() string {
	value := string(number)
	if len(value) > 0 && value[0] == '"' {
		return ""
	}
	return value
}

func parseAmount(value string) (int64, error) {
	if value == "" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "+") {
		return 0, errors.New("amount_inr must be a positive JSON number with at most two decimal places")
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" || (len(parts) == 2 && (len(parts[1]) == 0 || len(parts[1]) > 2)) {
		return 0, errors.New("amount_inr must be a positive JSON number with at most two decimal places")
	}
	rupees, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || rupees < 0 {
		return 0, errors.New("amount_inr is out of range")
	}
	paise := int64(0)
	if len(parts) == 2 {
		fraction := parts[1]
		if len(fraction) == 1 {
			fraction += "0"
		}
		paise, err = strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return 0, errors.New("amount_inr is invalid")
		}
	}
	if rupees > maximumTransactionPaise/100 || rupees*100+paise > maximumTransactionPaise {
		return 0, errors.New("amount_inr exceeds the supported maximum")
	}
	total := rupees*100 + paise
	if total <= 0 {
		return 0, errors.New("amount_inr must be greater than zero")
	}
	return total, nil
}

func parsePaise(value string) (int64, error) {
	amount, err := strconv.ParseInt(value, 10, 64)
	if err != nil || amount <= 0 {
		return 0, errors.New("amount_paise must be a positive JSON integer")
	}
	if amount > maximumTransactionPaise {
		return 0, errors.New("amount_paise exceeds the supported maximum")
	}
	return amount, nil
}

func MaskUPIID(upiID string) string {
	parts := strings.SplitN(upiID, "@", 2)
	if len(parts) != 2 || parts[0] == "" {
		return ""
	}
	maskedLength := len(parts[0]) - 1
	if maskedLength > 6 {
		maskedLength = 6
	}
	return parts[0][:1] + strings.Repeat("*", maskedLength) + "@" + parts[1]
}

func FormatINR(amountPaise int64) string {
	return fmt.Sprintf("%d.%02d", amountPaise/100, amountPaise%100)
}

var ErrInsufficientFunds = errors.New("insufficient wallet balance")
