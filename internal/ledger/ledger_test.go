package ledger

import (
	"errors"
	"testing"
	"time"
)

func d(y int, m time.Month, day int) time.Time {
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

func tx(id int64, payee, typ string, date time.Time, cents int64) Tx {
	return Tx{ID: id, Payee: payee, Type: typ, Date: date, Amount: cents}
}

func TestAddMonthClamps(t *testing.T) {
	cases := []struct {
		in, want time.Time
	}{
		{d(2024, 1, 31), d(2024, 2, 29)},
		{d(2025, 1, 31), d(2025, 2, 28)},
		{d(2024, 3, 31), d(2024, 4, 30)},
		{d(2026, 12, 10), d(2027, 1, 10)},
	}
	for _, tc := range cases {
		if got := AddMonth(tc.in); !got.Equal(tc.want) {
			t.Errorf("AddMonth(%s) = %s, want %s", tc.in.Format("2006-01-02"), got.Format("2006-01-02"), tc.want.Format("2006-01-02"))
		}
	}
}

func TestRunningBalances(t *testing.T) {
	today := d(2026, 3, 15)
	txs := []Tx{
		tx(4, "Paycheck", "i", d(2026, 4, 1), 200000),
		tx(1, "Paycheck", "i", d(2026, 3, 1), 200000),
		tx(3, "Groceries", "d", d(2026, 3, 20), -2500),
		tx(2, "Rent", "s", d(2026, 3, 10), -100000),
	}
	view := Running(txs, today)
	if len(view.Rows) != 4 {
		t.Fatalf("rows = %d", len(view.Rows))
	}
	// Newest first, balances still run from the oldest row.
	wantBal := []int64{297500, 97500, 100000, 200000}
	wantID := []int64{4, 3, 2, 1}
	for i, row := range view.Rows {
		if row.ID != wantID[i] || row.Balance != wantBal[i] {
			t.Errorf("row %d id=%d bal=%d, want id=%d bal=%d", i, row.ID, row.Balance, wantID[i], wantBal[i])
		}
	}
	if view.Rows[2].IsToday || view.Rows[0].IsToday {
		t.Error("only today's date should be marked")
	}
	if view.TodaysBalance != 100000 {
		t.Errorf("today's balance = %d, want 100000", view.TodaysBalance)
	}
	// Next income is Apr 1. Last non-income before it is Mar 20 groceries.
	if view.BalanceBeforeIncome != 97500 {
		t.Errorf("balance before income = %d, want 97500", view.BalanceBeforeIncome)
	}
}

func TestBalanceBeforeIncomeWhenPreviousRowIsIncome(t *testing.T) {
	today := d(2026, 3, 15)
	txs := []Tx{
		tx(1, "Rent", "s", d(2026, 1, 1), -10000),
		tx(2, "Paycheck", "i", d(2026, 2, 1), 50000),
		tx(3, "Paycheck", "i", d(2026, 4, 1), 50000),
	}
	view := Running(txs, today)
	// Last non-income before the April paycheck is January rent, balance -10000.
	// February income is skipped by the same rule the old screen used.
	if view.BalanceBeforeIncome != -10000 {
		t.Errorf("balance before income = %d, want -10000", view.BalanceBeforeIncome)
	}
	if view.TodaysBalance != 40000 {
		t.Errorf("today's balance = %d, want 40000", view.TodaysBalance)
	}
}

func TestNoFutureIncomeHidesBalanceBefore(t *testing.T) {
	today := d(2026, 3, 15)
	view := Running([]Tx{tx(1, "Rent", "s", d(2026, 3, 1), -500)}, today)
	if view.BalanceBeforeIncome != 0 {
		t.Errorf("got %d", view.BalanceBeforeIncome)
	}
}

func TestCashFlowSplitsYears(t *testing.T) {
	today := d(2026, 3, 15)
	txs := []Tx{
		tx(1, "Paycheck", "i", d(2025, 1, 15), 10000),
		tx(2, "Paycheck", "i", d(2026, 1, 15), 20000),
		tx(3, "Rent", "s", d(2026, 1, 20), -5000),
		tx(4, "Fun", "d", d(2026, 3, 2), -700),
		tx(5, "Bonus", "f", d(2026, 3, 3), 300),
		tx(6, "Misc", "o", d(2026, 3, 4), -50),
	}
	months := CashFlow(txs, today)
	if len(months) != 3 {
		t.Fatalf("months = %d, want 3", len(months))
	}
	if months[0].Label() != "Mar 2026" || !months[0].Current {
		t.Fatalf("first month = %+v", months[0])
	}
	if months[0].Discretionary != -700 || months[0].Future != 300 || months[0].Other != -50 || months[0].Total != -450 {
		t.Errorf("March = %+v", months[0])
	}
	if months[1].Label() != "Jan 2026" || months[1].Income != 20000 || months[1].Static != -5000 || months[1].Total != 15000 {
		t.Errorf("Jan 2026 = %+v", months[1])
	}
	if months[2].Label() != "Jan 2025" || months[2].Income != 10000 || months[2].Current {
		t.Errorf("Jan 2025 = %+v", months[2])
	}
}

func TestStaticCopiesDecemberUsesNextYear(t *testing.T) {
	today := d(2026, 12, 15)
	txs := []Tx{
		tx(1, "Rent", "s", d(2026, 1, 10), -100),
		tx(2, "Rent", "s", d(2026, 12, 10), -200),
		tx(3, "Paycheck", "i", d(2026, 12, 1), 500),
	}
	got, err := StaticCopies(txs, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("copies = %d, want 1", len(got))
	}
	if !got[0].Date.Equal(d(2027, 1, 10)) || got[0].Amount != -200 || got[0].Payee != "Rent" {
		t.Errorf("copy = %+v", got[0])
	}
}

func TestStaticCopiesRefusesWhenNextMonthHasStatic(t *testing.T) {
	today := d(2026, 3, 15)
	txs := []Tx{
		tx(1, "Rent", "s", d(2026, 3, 10), -100),
		tx(2, "Insurance", "s", d(2026, 4, 5), -50),
	}
	_, err := StaticCopies(txs, today)
	var exists StaticExistsError
	if !errors.As(err, &exists) || exists.Count != 1 {
		t.Fatalf("err = %v", err)
	}
}

func TestStaticCopiesNoneThisMonth(t *testing.T) {
	got, err := StaticCopies([]Tx{tx(1, "Paycheck", "i", d(2026, 3, 1), 10)}, d(2026, 3, 15))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d", len(got))
	}
}
