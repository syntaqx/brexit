package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// Store is the DB-backed ledger. Hot-path correctness lives here: every
// state change runs inside a single Postgres transaction, balance updates
// take SELECT ... FOR UPDATE on the affected account-balance rows, and the
// double-entry invariant is enforced before any write touches disk.
type Store struct {
	pool  *pgxpool.Pool
	clock clock.Clock
}

// NewStore builds a Store. clk may be nil (defaults to clock.System).
func NewStore(pool *pgxpool.Pool, clk clock.Clock) *Store {
	if clk == nil {
		clk = clock.System{}
	}
	return &Store{pool: pool, clock: clk}
}

// CreateAccount creates a new account and seeds its balance row.
func (s *Store) CreateAccount(ctx context.Context, req CreateAccountRequest) (*Account, error) {
	if req.NormalSide == "" {
		req.NormalSide = NormalSideFor(req.Type)
	}
	if req.LegalEntityID == "" {
		return nil, errors.New("ledger: legal_entity_id is required")
	}
	if req.Currency == "" {
		return nil, errors.New("ledger: currency is required")
	}

	acc := &Account{
		ID:            ids.NewAccountID(),
		LegalEntityID: req.LegalEntityID,
		Type:          req.Type,
		NormalSide:    req.NormalSide,
		Currency:      req.Currency,
		Name:          req.Name,
		ExternalRef:   req.ExternalRef,
		CreditLimit:   money.New(req.CreditLimitMinor, req.Currency),
		CreatedAt:     s.clock.Now(),
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
        INSERT INTO ledger_accounts (
            id, legal_entity_id, type, normal_side, currency, name, external_ref,
            credit_limit_minor, created_at
        ) VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9)
    `,
		string(acc.ID), string(acc.LegalEntityID),
		string(acc.Type), string(acc.NormalSide),
		string(acc.Currency), acc.Name, acc.ExternalRef,
		acc.CreditLimit.Minor(), acc.CreatedAt,
	); err != nil {
		return nil, translateConflict(err, ErrDuplicateExternalRef)
	}

	if _, err := tx.Exec(ctx, `
        INSERT INTO ledger_account_balances (account_id, currency, posted_minor, hold_minor, updated_at)
        VALUES ($1, $2, 0, 0, $3)
    `, string(acc.ID), string(acc.Currency), acc.CreatedAt); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return acc, nil
}

// GetAccount fetches a single account by ID.
func (s *Store) GetAccount(ctx context.Context, id ids.AccountID) (*Account, error) {
	row := s.pool.QueryRow(ctx, `
        SELECT id, legal_entity_id, type, normal_side, currency, name,
               coalesce(external_ref, ''), credit_limit_minor, closed_at, created_at
        FROM ledger_accounts WHERE id = $1
    `, string(id))
	var acc Account
	var legalEntity, typ, side, cur, name, extRef string
	var creditLimitMinor int64
	var closedAt *time.Time
	if err := row.Scan(&acc.ID, &legalEntity, &typ, &side, &cur, &name, &extRef,
		&creditLimitMinor, &closedAt, &acc.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAccountNotFound
		}
		return nil, err
	}
	acc.LegalEntityID = ids.LegalEntityID(legalEntity)
	acc.Type = AccountType(typ)
	acc.NormalSide = NormalSide(side)
	acc.Currency = money.Currency(cur)
	acc.Name = name
	acc.ExternalRef = extRef
	acc.CreditLimit = money.New(creditLimitMinor, acc.Currency)
	acc.ClosedAt = closedAt
	return &acc, nil
}

// PostTransaction atomically inserts a transaction and its entries, then
// updates each touched account's posted_minor. Entries must balance per
// currency; the function rejects unbalanced input before touching disk.
func (s *Store) PostTransaction(ctx context.Context, req PostTransactionRequest) (*Transaction, error) {
	if err := ValidateBalanced(req.Entries); err != nil {
		return nil, err
	}
	dbTx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dbTx.Rollback(ctx) }()
	txn, err := s.applyTransaction(ctx, dbTx, req)
	if err != nil {
		return nil, err
	}
	if err := dbTx.Commit(ctx); err != nil {
		return nil, err
	}
	return txn, nil
}

// applyTransaction is the shared inner write path used by PostTransaction
// and ClearHold. It assumes dbTx is open and the caller will Commit. It
// also assumes ValidateBalanced has already run on req.Entries.
func (s *Store) applyTransaction(ctx context.Context, dbTx pgx.Tx, req PostTransactionRequest) (*Transaction, error) {
	now := s.clock.Now()
	if req.OccurredAt.IsZero() {
		req.OccurredAt = now
	}
	txn := &Transaction{
		ID:            ids.NewTransactionID(),
		LegalEntityID: req.LegalEntityID,
		Type:          req.Type,
		Status:        TxnStatusPosted,
		ExternalRef:   req.ExternalRef,
		Memo:          req.Memo,
		OccurredAt:    req.OccurredAt,
		PostedAt:      &now,
		CreatedAt:     now,
	}
	if _, err := dbTx.Exec(ctx, `
        INSERT INTO ledger_transactions (
            id, legal_entity_id, type, status, external_ref, memo,
            occurred_at, posted_at, created_at
        ) VALUES ($1,$2,$3,'posted',NULLIF($4,''),$5,$6,$7,$8)
    `, string(txn.ID), string(txn.LegalEntityID), string(txn.Type),
		txn.ExternalRef, txn.Memo, txn.OccurredAt, now, now,
	); err != nil {
		return nil, translateConflict(err, ErrDuplicateExternalRef)
	}

	// Lock all touched balance rows up-front, in deterministic order, to
	// avoid deadlocks across concurrent postings.
	accountSet := uniqueAccountsInOrder(req.Entries)
	if err := lockBalances(ctx, dbTx, accountSet); err != nil {
		return nil, err
	}
	normals, err := accountNormals(ctx, dbTx, accountSet)
	if err != nil {
		return nil, err
	}

	for _, e := range req.Entries {
		normal, ok := normals[e.AccountID]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrAccountNotFound, e.AccountID)
		}
		entry := Entry{
			ID:            ids.NewEntryID(),
			TransactionID: txn.ID,
			AccountID:     e.AccountID,
			Side:          e.Side,
			Amount:        e.Amount,
			CreatedAt:     now,
		}
		txn.Entries = append(txn.Entries, entry)
		if _, err := dbTx.Exec(ctx, `
            INSERT INTO ledger_entries (
                id, transaction_id, account_id, side, amount_minor, currency, created_at
            ) VALUES ($1,$2,$3,$4,$5,$6,$7)
        `, string(entry.ID), string(entry.TransactionID), string(entry.AccountID),
			string(entry.Side), entry.Amount.Minor(), string(entry.Amount.Currency()), now,
		); err != nil {
			return nil, err
		}
		delta := AppliedDelta(normal, e.Side, e.Amount.Minor())
		if _, err := dbTx.Exec(ctx, `
            UPDATE ledger_account_balances
               SET posted_minor = posted_minor + $1, updated_at = $2
             WHERE account_id = $3
        `, delta, now, string(e.AccountID)); err != nil {
			return nil, err
		}
	}
	return txn, nil
}

// ClearHold captures an active hold by releasing its reservation and
// posting req.Entries in the same DB transaction. The caller supplies
// req.Entries; ClearHold validates they balance per currency and that the
// hold is active. The posted transaction is linked back to the hold via
// ledger_holds.cleared_txn_id.
func (s *Store) ClearHold(ctx context.Context, req ClearHoldRequest) (*Transaction, error) {
	if err := ValidateBalanced(req.Entries); err != nil {
		return nil, err
	}
	now := s.clock.Now()

	dbTx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dbTx.Rollback(ctx) }()

	var holdAccount string
	var holdAmount int64
	var holdStatus string
	if err := dbTx.QueryRow(ctx, `
        SELECT account_id, amount_minor, status
          FROM ledger_holds WHERE id = $1 FOR UPDATE
    `, string(req.HoldID)).Scan(&holdAccount, &holdAmount, &holdStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrHoldNotFound
		}
		return nil, err
	}
	if HoldStatus(holdStatus) != HoldActive {
		return nil, ErrHoldNotActive
	}

	txn, err := s.applyTransaction(ctx, dbTx, PostTransactionRequest{
		LegalEntityID: req.LegalEntityID,
		Type:          req.Type,
		Entries:       req.Entries,
		ExternalRef:   req.ExternalRef,
		Memo:          req.Memo,
		OccurredAt:    req.OccurredAt,
	})
	if err != nil {
		return nil, err
	}

	if _, err := dbTx.Exec(ctx, `
        UPDATE ledger_holds
           SET status='cleared', cleared_at=$1, cleared_txn_id=$2
         WHERE id=$3
    `, now, string(txn.ID), string(req.HoldID)); err != nil {
		return nil, err
	}
	if _, err := dbTx.Exec(ctx, `
        UPDATE ledger_account_balances
           SET hold_minor = hold_minor - $1, updated_at = $2
         WHERE account_id = $3
    `, holdAmount, now, holdAccount); err != nil {
		return nil, err
	}

	if err := dbTx.Commit(ctx); err != nil {
		return nil, err
	}
	return txn, nil
}

// PlaceHold reserves the given amount against an account, taking
// SELECT ... FOR UPDATE on the account-balance row so concurrent holds
// serialize and cannot overspend.
func (s *Store) PlaceHold(ctx context.Context, req PlaceHoldRequest) (*Hold, error) {
	if req.Amount.Minor() <= 0 {
		return nil, ErrAmountNotPositive
	}
	now := s.clock.Now()

	dbTx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dbTx.Rollback(ctx) }()

	var postedMinor, holdMinor, creditLimitMinor int64
	var currency string
	if err := dbTx.QueryRow(ctx, `
        SELECT b.posted_minor, b.hold_minor, b.currency, a.credit_limit_minor
          FROM ledger_account_balances b
          JOIN ledger_accounts a ON a.id = b.account_id
         WHERE b.account_id = $1
         FOR UPDATE OF b
    `, string(req.AccountID)).Scan(&postedMinor, &holdMinor, &currency, &creditLimitMinor); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAccountNotFound
		}
		return nil, err
	}
	if money.Currency(currency) != req.Amount.Currency() {
		return nil, fmt.Errorf("%w: account=%s amount=%s",
			ErrCurrencyMismatch, currency, req.Amount.Currency())
	}

	available := postedMinor + creditLimitMinor - holdMinor
	if available < req.Amount.Minor() {
		return nil, fmt.Errorf("%w: available=%d requested=%d",
			ErrInsufficientFunds, available, req.Amount.Minor())
	}

	h := &Hold{
		ID:          ids.NewHoldID(),
		AccountID:   req.AccountID,
		Amount:      req.Amount,
		Status:      HoldActive,
		ExternalRef: req.ExternalRef,
		PlacedAt:    now,
		ExpiresAt:   req.ExpiresAt,
	}
	if _, err := dbTx.Exec(ctx, `
        INSERT INTO ledger_holds (
            id, account_id, amount_minor, currency, status, external_ref, placed_at, expires_at
        ) VALUES ($1,$2,$3,$4,'active',NULLIF($5,''),$6,$7)
    `, string(h.ID), string(h.AccountID), h.Amount.Minor(), string(h.Amount.Currency()),
		h.ExternalRef, h.PlacedAt, h.ExpiresAt,
	); err != nil {
		return nil, translateConflict(err, ErrDuplicateExternalRef)
	}
	if _, err := dbTx.Exec(ctx, `
        UPDATE ledger_account_balances
           SET hold_minor = hold_minor + $1, updated_at = $2
         WHERE account_id = $3
    `, req.Amount.Minor(), now, string(req.AccountID)); err != nil {
		return nil, err
	}
	if err := dbTx.Commit(ctx); err != nil {
		return nil, err
	}
	return h, nil
}

// VoidHold cancels an active hold and returns its reserved amount to
// available balance. Idempotent against non-active holds (returns
// ErrHoldNotActive without side effects).
func (s *Store) VoidHold(ctx context.Context, id ids.HoldID) error {
	now := s.clock.Now()
	dbTx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = dbTx.Rollback(ctx) }()

	var accountID string
	var amountMinor int64
	var status string
	if err := dbTx.QueryRow(ctx, `
        SELECT account_id, amount_minor, status
          FROM ledger_holds WHERE id = $1 FOR UPDATE
    `, string(id)).Scan(&accountID, &amountMinor, &status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrHoldNotFound
		}
		return err
	}
	if HoldStatus(status) != HoldActive {
		return ErrHoldNotActive
	}
	if _, err := dbTx.Exec(ctx, `
        SELECT 1 FROM ledger_account_balances WHERE account_id = $1 FOR UPDATE
    `, accountID); err != nil {
		return err
	}
	if _, err := dbTx.Exec(ctx, `
        UPDATE ledger_holds SET status='voided', cleared_at=$1 WHERE id=$2
    `, now, string(id)); err != nil {
		return err
	}
	if _, err := dbTx.Exec(ctx, `
        UPDATE ledger_account_balances
           SET hold_minor = hold_minor - $1, updated_at = $2
         WHERE account_id = $3
    `, amountMinor, now, accountID); err != nil {
		return err
	}
	return dbTx.Commit(ctx)
}

// GetHoldByExternalRef returns the hold previously placed against
// (account_id, external_ref). Used by the auth engine to make vendor
// retries idempotent: a duplicate authorization with the same external
// reference resolves to the original hold instead of double-charging.
// Returns ErrHoldNotFound if no row matches.
func (s *Store) GetHoldByExternalRef(ctx context.Context, accountID ids.AccountID, externalRef string) (*Hold, error) {
	if externalRef == "" {
		return nil, ErrHoldNotFound
	}
	var (
		h          Hold
		amount     int64
		currency   string
		status     string
		extRef     *string
		expires    *time.Time
		clearedAt  *time.Time
		clearedTxn *string
	)
	err := s.pool.QueryRow(ctx, `
        SELECT id, account_id, amount_minor, currency, status, external_ref,
               placed_at, cleared_at, expires_at, cleared_txn_id
          FROM ledger_holds
         WHERE account_id = $1 AND external_ref = $2
         ORDER BY placed_at DESC
         LIMIT 1
    `, string(accountID), externalRef).Scan(
		&h.ID, &h.AccountID, &amount, &currency, &status, &extRef,
		&h.PlacedAt, &clearedAt, &expires, &clearedTxn,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrHoldNotFound
		}
		return nil, err
	}
	h.Amount = money.New(amount, money.Currency(currency))
	h.Status = HoldStatus(status)
	if extRef != nil {
		h.ExternalRef = *extRef
	}
	h.ExpiresAt = expires
	h.ClearedAt = clearedAt
	if clearedTxn != nil {
		txnID := ids.TransactionID(*clearedTxn)
		h.ClearedTxnID = &txnID
	}
	return &h, nil
}

// GetBalance returns the posted, hold, and available totals for an
// account. Reads the materialized projection joined to the account row
// for the per-account credit limit - no entry-table scan.
func (s *Store) GetBalance(ctx context.Context, id ids.AccountID) (*Balance, error) {
	var postedMinor, holdMinor, creditLimitMinor int64
	var currency string
	if err := s.pool.QueryRow(ctx, `
        SELECT b.posted_minor, b.hold_minor, b.currency, a.credit_limit_minor
          FROM ledger_account_balances b
          JOIN ledger_accounts a ON a.id = b.account_id
         WHERE b.account_id = $1
    `, string(id)).Scan(&postedMinor, &holdMinor, &currency, &creditLimitMinor); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAccountNotFound
		}
		return nil, err
	}
	c := money.Currency(currency)
	return &Balance{
		AccountID:   id,
		Currency:    c,
		Posted:      money.New(postedMinor, c),
		Hold:        money.New(holdMinor, c),
		Available:   money.New(postedMinor+creditLimitMinor-holdMinor, c),
		CreditLimit: money.New(creditLimitMinor, c),
	}, nil
}

// ---- helpers ----

func uniqueAccountsInOrder(entries []EntryInput) []ids.AccountID {
	seen := map[ids.AccountID]bool{}
	out := make([]ids.AccountID, 0, len(entries))
	for _, e := range entries {
		if !seen[e.AccountID] {
			seen[e.AccountID] = true
			out = append(out, e.AccountID)
		}
	}
	// Deterministic order = caller-provided insertion order, dedup'd.
	// Sort by ID string to avoid lock-ordering deadlocks across callers
	// who happen to specify the same accounts in opposing orders.
	sortAccountIDs(out)
	return out
}

func sortAccountIDs(s []ids.AccountID) {
	// insertion sort; expected len is small (typically 2-4)
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func lockBalances(ctx context.Context, tx pgx.Tx, accounts []ids.AccountID) error {
	for _, id := range accounts {
		if _, err := tx.Exec(ctx,
			`SELECT 1 FROM ledger_account_balances WHERE account_id = $1 FOR UPDATE`,
			string(id),
		); err != nil {
			return err
		}
	}
	return nil
}

func accountNormals(ctx context.Context, tx pgx.Tx, accounts []ids.AccountID) (map[ids.AccountID]NormalSide, error) {
	out := make(map[ids.AccountID]NormalSide, len(accounts))
	for _, id := range accounts {
		var side string
		err := tx.QueryRow(ctx,
			`SELECT normal_side FROM ledger_accounts WHERE id = $1`, string(id),
		).Scan(&side)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, fmt.Errorf("%w: %s", ErrAccountNotFound, id)
			}
			return nil, err
		}
		out[id] = NormalSide(side)
	}
	return out, nil
}

func translateConflict(err error, target error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgerrcode.UniqueViolation {
		return target
	}
	return err
}
