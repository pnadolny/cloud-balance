// Package store is the SQLite ledger: payees and transactions.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"cloud-balance/internal/ledger"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("payee already exists")
	ErrInUse    = errors.New("cannot delete as there are transactions associated with this payee")
	ErrNotEmpty = errors.New("database already has payees or transactions")
)

const schema = `
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS payees (
  name        TEXT PRIMARY KEY,
  type        TEXT NOT NULL CHECK (type IN ('i','s','d','f','o')),
  description TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS transactions (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  payee   TEXT NOT NULL REFERENCES payees(name),
  date    TEXT NOT NULL,
  amount  INTEGER NOT NULL,
  memo    TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS transactions_date ON transactions(date);
CREATE INDEX IF NOT EXISTS transactions_payee ON transactions(payee);
`

// Payee is a named category. Type is i, s, d, f, or o.
type Payee struct {
	Name        string
	Type        string
	Description string
}

// Transaction is one ledger row. Type is copied from the payee on read.
type Transaction struct {
	ID     int64
	Payee  string
	Type   string
	Date   time.Time
	Amount int64
	Memo   string
}

// Summary is the written ledger, used to check an import.
type Summary struct {
	Payees       int
	Transactions int
	Cents        int64
	Min          string
	Max          string
}

// Store is one SQLite file.
type Store struct {
	db *sql.DB
}

// Open creates the file and schema if needed.
func Open(path string) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := (&url.URL{
		Scheme:   "file",
		Path:     abs,
		RawQuery: "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)",
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	for _, stmt := range strings.Split(schema, ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("schema: %w", err)
		}
	}
	// The old Angular client saved the JavaScript value undefined as the word "undefined".
	if _, err := db.Exec(`UPDATE transactions SET memo = '' WHERE memo = 'undefined'`); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// cleanMemo drops the literal "undefined" the old client wrote when a transaction had no memo.
func cleanMemo(s string) string {
	s = strings.TrimSpace(s)
	if s == "undefined" {
		return ""
	}
	return s
}

func (s *Store) Close() error {
	return s.db.Close()
}

func validType(t string) bool {
	switch t {
	case "i", "s", "d", "f", "o":
		return true
	default:
		return false
	}
}

// CreatePayee inserts a payee. The name is trimmed and is the identity.
func (s *Store) CreatePayee(p Payee) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("name is required")
	}
	if !validType(p.Type) {
		return fmt.Errorf("type must be income, static, discretionary, future, or other")
	}
	_, err := s.db.Exec(
		`INSERT INTO payees (name, type, description) VALUES (?, ?, ?)`,
		p.Name, p.Type, p.Description,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "constraint") {
			return ErrExists
		}
		return err
	}
	return nil
}

// UpdatePayee changes type and description. The name stays the identity.
func (s *Store) UpdatePayee(name, typ, description string) error {
	if !validType(typ) {
		return fmt.Errorf("type must be income, static, discretionary, future, or other")
	}
	res, err := s.db.Exec(
		`UPDATE payees SET type = ?, description = ? WHERE name = ?`,
		typ, description, name,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UnusedPayees returns payee names that have no transactions, ordered by name.
func (s *Store) UnusedPayees() ([]string, error) {
	return unusedPayeeNames(s.db)
}

// DeleteUnusedPayees removes payees that have no transactions.
// The returned names are the ones removed, ordered by name.
func (s *Store) DeleteUnusedPayees() ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	names, err := unusedPayeeNames(tx)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return nil, nil
	}
	res, err := tx.Exec(`
		DELETE FROM payees
		WHERE NOT EXISTS (
			SELECT 1 FROM transactions t WHERE t.payee = payees.name
		)`)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if int(n) != len(names) {
		return nil, fmt.Errorf("deleted %d unused payees, expected %d", n, len(names))
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return names, nil
}

type rower interface {
	Query(string, ...any) (*sql.Rows, error)
}

func unusedPayeeNames(q rower) ([]string, error) {
	rows, err := q.Query(`
		SELECT name FROM payees p
		WHERE NOT EXISTS (
			SELECT 1 FROM transactions t WHERE t.payee = p.name
		)
		ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// DeletePayee refuses when any transaction still uses the name.
func (s *Store) DeletePayee(name string) error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM transactions WHERE payee = ?`, name).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrInUse
	}
	res, err := s.db.Exec(`DELETE FROM payees WHERE name = ?`, name)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListPayees returns payees ordered by name.
func (s *Store) ListPayees() ([]Payee, error) {
	rows, err := s.db.Query(`SELECT name, type, description FROM payees ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payee
	for rows.Next() {
		var p Payee
		if err := rows.Scan(&p.Name, &p.Type, &p.Description); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPayee loads one payee.
func (s *Store) GetPayee(name string) (Payee, error) {
	var p Payee
	err := s.db.QueryRow(`SELECT name, type, description FROM payees WHERE name = ?`, name).
		Scan(&p.Name, &p.Type, &p.Description)
	if errors.Is(err, sql.ErrNoRows) {
		return Payee{}, ErrNotFound
	}
	return p, err
}

// CreateTransaction inserts a row and returns its id. Payee is not changed later.
func (s *Store) CreateTransaction(t Transaction) (int64, error) {
	if _, err := s.GetPayee(t.Payee); err != nil {
		return 0, err
	}
	res, err := s.db.Exec(
		`INSERT INTO transactions (payee, date, amount, memo) VALUES (?, ?, ?, ?)`,
		t.Payee, ledger.Civil(t.Date).Format("2006-01-02"), t.Amount, cleanMemo(t.Memo),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateTransaction changes date, amount, and memo. The payee stays.
func (s *Store) UpdateTransaction(t Transaction) error {
	res, err := s.db.Exec(
		`UPDATE transactions SET date = ?, amount = ?, memo = ? WHERE id = ?`,
		ledger.Civil(t.Date).Format("2006-01-02"), t.Amount, cleanMemo(t.Memo), t.ID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteTransaction removes one row.
func (s *Store) DeleteTransaction(id int64) error {
	res, err := s.db.Exec(`DELETE FROM transactions WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetTransaction loads one row, including the payee type.
func (s *Store) GetTransaction(id int64) (Transaction, error) {
	var t Transaction
	var date string
	err := s.db.QueryRow(`
		SELECT t.id, t.payee, p.type, t.date, t.amount, t.memo
		FROM transactions t
		JOIN payees p ON p.name = t.payee
		WHERE t.id = ?`, id).Scan(&t.ID, &t.Payee, &t.Type, &date, &t.Amount, &t.Memo)
	if errors.Is(err, sql.ErrNoRows) {
		return Transaction{}, ErrNotFound
	}
	if err != nil {
		return Transaction{}, err
	}
	t.Memo = cleanMemo(t.Memo)
	t.Date, err = time.Parse("2006-01-02", date)
	return t, err
}

// ListTransactions returns every row, oldest first.
func (s *Store) ListTransactions() ([]Transaction, error) {
	rows, err := s.db.Query(`
		SELECT t.id, t.payee, p.type, t.date, t.amount, t.memo
		FROM transactions t
		JOIN payees p ON p.name = t.payee
		ORDER BY t.date ASC, t.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Transaction
	for rows.Next() {
		var t Transaction
		var date string
		if err := rows.Scan(&t.ID, &t.Payee, &t.Type, &date, &t.Amount, &t.Memo); err != nil {
			return nil, err
		}
		t.Memo = cleanMemo(t.Memo)
		t.Date, err = time.Parse("2006-01-02", date)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CopyTransaction inserts a new row from an existing one.
// When nextMonth is set, the date moves forward one month.
func (s *Store) CopyTransaction(id int64, nextMonth bool) (int64, error) {
	t, err := s.GetTransaction(id)
	if err != nil {
		return 0, err
	}
	if nextMonth {
		t.Date = ledger.AddMonth(t.Date)
	}
	return s.CreateTransaction(t)
}

// CopyStaticForward copies this month's static rows onto the same day next month.
// It writes nothing when next month already has any static row.
func (s *Store) CopyStaticForward(today time.Time) (int, error) {
	txs, err := s.ListTransactions()
	if err != nil {
		return 0, err
	}
	copies, err := ledger.StaticCopies(toLedger(txs), today)
	if err != nil || len(copies) == 0 {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, c := range copies {
		if _, err := tx.Exec(
			`INSERT INTO transactions (payee, date, amount, memo) VALUES (?, ?, ?, ?)`,
			c.Payee, c.Date.Format("2006-01-02"), c.Amount, cleanMemo(c.Memo),
		); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(copies), nil
}

// Import writes a full ledger into an empty database. Transaction ids are kept.
func (s *Store) Import(payees []Payee, txs []Transaction) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var payeeN, txN int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM payees`).Scan(&payeeN); err != nil {
		return err
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM transactions`).Scan(&txN); err != nil {
		return err
	}
	if payeeN+txN > 0 {
		return ErrNotEmpty
	}
	for _, p := range payees {
		if _, err := tx.Exec(
			`INSERT INTO payees (name, type, description) VALUES (?, ?, ?)`,
			p.Name, p.Type, p.Description,
		); err != nil {
			return fmt.Errorf("payee %q: %w", p.Name, err)
		}
	}
	for _, t := range txs {
		if t.ID <= 0 {
			return fmt.Errorf("transaction id must be positive")
		}
		if _, err := tx.Exec(
			`INSERT INTO transactions (id, payee, date, amount, memo) VALUES (?, ?, ?, ?, ?)`,
			t.ID, t.Payee, t.Date.Format("2006-01-02"), t.Amount, cleanMemo(t.Memo),
		); err != nil {
			return fmt.Errorf("transaction %d: %w", t.ID, err)
		}
	}
	return tx.Commit()
}

// Summary counts what was written.
func (s *Store) Summary() (Summary, error) {
	var sum Summary
	var min, max sql.NullString
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM payees`).Scan(&sum.Payees); err != nil {
		return Summary{}, err
	}
	err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(amount), 0), MIN(date), MAX(date) FROM transactions`).
		Scan(&sum.Transactions, &sum.Cents, &min, &max)
	if err != nil {
		return Summary{}, err
	}
	sum.Min, sum.Max = min.String, max.String
	return sum, nil
}

func toLedger(txs []Transaction) []ledger.Tx {
	out := make([]ledger.Tx, len(txs))
	for i, t := range txs {
		out[i] = ledger.Tx{
			ID: t.ID, Payee: t.Payee, Type: t.Type,
			Date: t.Date, Amount: t.Amount, Memo: t.Memo,
		}
	}
	return out
}

// ParseDate reads a civil date.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("date must be YYYY-MM-DD")
	}
	return ledger.Civil(t), nil
}
