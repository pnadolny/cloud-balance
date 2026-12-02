package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cloud-balance/internal/ledger"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

func TestPayeeAndTransactionCRUD(t *testing.T) {
	s := openTest(t)
	if err := s.CreatePayee(Payee{Name: "  Rent  ", Type: "s"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreatePayee(Payee{Name: "Rent", Type: "s"}); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate: %v", err)
	}
	id, err := s.CreateTransaction(Transaction{Payee: "Rent", Date: d(2026, 3, 10), Amount: -100000, Memo: "march"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTransaction(Transaction{ID: id, Payee: "nope", Date: d(2026, 3, 11), Amount: -90000, Memo: "edited"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTransaction(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Payee != "Rent" || got.Amount != -90000 || got.Memo != "edited" || got.Type != "s" {
		t.Fatalf("updated = %+v", got)
	}
	if !got.Date.Equal(d(2026, 3, 11)) {
		t.Fatalf("date = %s", got.Date)
	}
	if err := s.DeletePayee("Rent"); !errors.Is(err, ErrInUse) {
		t.Fatalf("delete in use: %v", err)
	}
	if err := s.DeleteTransaction(id); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePayee("Rent"); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteUnusedPayees(t *testing.T) {
	s := openTest(t)
	for _, p := range []Payee{{Name: "Rent", Type: "s"}, {Name: "Old", Type: "o"}, {Name: "Gone", Type: "d"}} {
		if err := s.CreatePayee(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CreateTransaction(Transaction{Payee: "Rent", Date: d(2026, 3, 1), Amount: -1}); err != nil {
		t.Fatal(err)
	}
	unused, err := s.UnusedPayees()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(unused, ",") != "Gone,Old" {
		t.Fatalf("unused = %v", unused)
	}
	deleted, err := s.DeleteUnusedPayees()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(deleted, ",") != "Gone,Old" {
		t.Fatalf("deleted = %v", deleted)
	}
	left, err := s.ListPayees()
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].Name != "Rent" {
		t.Fatalf("payees = %+v", left)
	}
	txs, err := s.ListTransactions()
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 1 || txs[0].Payee != "Rent" {
		t.Fatalf("transactions = %+v", txs)
	}
	again, err := s.DeleteUnusedPayees()
	if err != nil || len(again) != 0 {
		t.Fatalf("second delete = %v, %v", again, err)
	}
}

func TestCopyStaticForwardDecember(t *testing.T) {
	s := openTest(t)
	for _, p := range []Payee{{Name: "Rent", Type: "s"}, {Name: "Paycheck", Type: "i"}} {
		if err := s.CreatePayee(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CreateTransaction(Transaction{Payee: "Rent", Date: d(2026, 1, 10), Amount: -100}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTransaction(Transaction{Payee: "Rent", Date: d(2026, 12, 10), Amount: -200, Memo: "dec"}); err != nil {
		t.Fatal(err)
	}
	n, err := s.CopyStaticForward(d(2026, 12, 15))
	if err != nil || n != 1 {
		t.Fatalf("copy = %d, %v", n, err)
	}
	txs, err := s.ListTransactions()
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, tx := range txs {
		if tx.Date.Equal(d(2027, 1, 10)) && tx.Amount == -200 && tx.Memo == "dec" && tx.Payee == "Rent" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing January 2027 copy: %+v", txs)
	}
	if _, err := s.CopyStaticForward(d(2026, 12, 15)); !errors.As(err, new(ledger.StaticExistsError)) {
		t.Fatalf("second copy: %v", err)
	}
}

func TestUndefinedMemoIsBlank(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreatePayee(Payee{Name: "Kenneth L. Maun", Type: "o"}); err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateTransaction(Transaction{
		Payee: "Kenneth L. Maun", Date: d(2027, 1, 29), Amount: -575479, Memo: " undefined ",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTransaction(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Memo != "" {
		t.Fatalf("created memo %q", got.Memo)
	}
	if _, err := s.db.Exec(`UPDATE transactions SET memo = 'undefined' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	var memo string
	if err := s.db.QueryRow(`SELECT memo FROM transactions WHERE id = ?`, id).Scan(&memo); err != nil {
		t.Fatal(err)
	}
	if memo != "" {
		t.Fatalf("stored memo %q", memo)
	}
	rows, err := s.ListTransactions()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Memo != "" || rows[0].Payee != "Kenneth L. Maun" {
		t.Fatalf("%+v", rows)
	}
}

func TestImportKeepsIDsAndRefusesASecondTime(t *testing.T) {
	s := openTest(t)
	err := s.Import(
		[]Payee{{Name: "Rent", Type: "s", Description: "apt"}},
		[]Transaction{{ID: 42, Payee: "Rent", Date: d(2014, 5, 2), Amount: -150050, Memo: "first"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTransaction(42)
	if err != nil {
		t.Fatal(err)
	}
	if got.Memo != "first" || got.Amount != -150050 {
		t.Fatalf("%+v", got)
	}
	sum, err := s.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if sum.Payees != 1 || sum.Transactions != 1 || sum.Cents != -150050 || sum.Min != "2014-05-02" || sum.Max != "2014-05-02" {
		t.Fatalf("summary = %+v", sum)
	}
	id, err := s.CreateTransaction(Transaction{Payee: "Rent", Date: d(2014, 6, 2), Amount: -1})
	if err != nil {
		t.Fatal(err)
	}
	if id <= 42 {
		t.Fatalf("new id %d collided with imported id", id)
	}
	if err := s.Import(nil, nil); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("second import: %v", err)
	}
}
