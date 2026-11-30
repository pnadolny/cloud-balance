// Package ledger is the cash-account math that used to live in the Angular client.
package ledger

import (
	"fmt"
	"time"
)

// Tx is one posted row. Type comes from the payee: i, s, d, f, or o.
type Tx struct {
	ID     int64
	Payee  string
	Type   string
	Date   time.Time
	Amount int64
	Memo   string
}

// Row is a transaction plus its running balance from the oldest row forward.
type Row struct {
	Tx
	Balance int64
	IsToday bool
}

// View is the transaction list as the screen shows it, newest first.
type View struct {
	Rows                []Row
	TodaysBalance       int64
	BalanceBeforeIncome int64
}

// Month is one cash-flow row.
type Month struct {
	Year          int
	Month         time.Month
	Income        int64
	Static        int64
	Discretionary int64
	Future        int64
	Other         int64
	Total         int64
	Current       bool
}

// Label is the cash-flow month heading, such as "Jan 2026".
func (m Month) Label() string {
	return time.Date(m.Year, m.Month, 1, 0, 0, 0, 0, time.UTC).Format("Jan 2006")
}

// StaticExistsError means next month already has static transactions.
type StaticExistsError struct {
	Count int
}

func (e StaticExistsError) Error() string {
	if e.Count == 1 {
		return "1 static transaction already exists next month"
	}
	return fmt.Sprintf("%d static transactions already exist next month", e.Count)
}

// Civil returns the calendar day of t as midnight UTC.
// The location of t decides which calendar day that is.
func Civil(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// AddMonth returns the same day in the next month, clamped to the last day.
func AddMonth(t time.Time) time.Time {
	t = Civil(t)
	y, m, d := t.Date()
	m++
	if m > 12 {
		m = 1
		y++
	}
	last := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if d > last {
		d = last
	}
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func sameMonth(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month()
}

// Running computes balances. todaysBalance is the balance after the latest
// transaction on or before today. BalanceBeforeIncome is the running balance
// of the last non-income transaction before the next income dated after today.
// It is zero when there is no future income or no such row.
func Running(txs []Tx, today time.Time) View {
	today = Civil(today)
	rows := append([]Tx(nil), txs...)
	sortTx(rows)

	var view View
	var bal int64
	var seenToday bool
	for _, t := range rows {
		t.Date = Civil(t.Date)
		bal += t.Amount
		row := Row{Tx: t, Balance: bal, IsToday: t.Date.Equal(today)}
		view.Rows = append(view.Rows, row)
		if !t.Date.After(today) {
			view.TodaysBalance = bal
			seenToday = true
		}
	}
	if !seenToday {
		view.TodaysBalance = 0
	}
	view.BalanceBeforeIncome = balanceBeforeIncome(view.Rows, today)

	for i, j := 0, len(view.Rows)-1; i < j; i, j = i+1, j-1 {
		view.Rows[i], view.Rows[j] = view.Rows[j], view.Rows[i]
	}
	return view
}

func balanceBeforeIncome(oldestFirst []Row, today time.Time) int64 {
	var next time.Time
	foundNext := false
	for _, r := range oldestFirst {
		if r.Type == "i" && r.Date.After(today) {
			next = r.Date
			foundNext = true
			break
		}
	}
	if !foundNext {
		return 0
	}
	var result int64
	var found bool
	for _, r := range oldestFirst {
		if !r.Date.Before(next) {
			break
		}
		if r.Type != "i" {
			result = r.Balance
			found = true
		}
	}
	if !found {
		return 0
	}
	return result
}

// CashFlow sums each calendar year-month. Newest month is first.
func CashFlow(txs []Tx, today time.Time) []Month {
	today = Civil(today)
	type key struct {
		y int
		m time.Month
	}
	by := map[key]*Month{}
	var order []key
	for _, t := range txs {
		d := Civil(t.Date)
		k := key{d.Year(), d.Month()}
		m, ok := by[k]
		if !ok {
			m = &Month{Year: k.y, Month: k.m, Current: sameMonth(d, today)}
			by[k] = m
			order = append(order, k)
		}
		switch t.Type {
		case "i":
			m.Income += t.Amount
		case "s":
			m.Static += t.Amount
		case "d":
			m.Discretionary += t.Amount
		case "f":
			m.Future += t.Amount
		default:
			m.Other += t.Amount
		}
		m.Total += t.Amount
	}
	out := make([]Month, len(order))
	for i, k := range order {
		out[i] = *by[k]
	}
	sortMonths(out)
	return out
}

// StaticCopies lists the static rows to create for next month.
// It refuses when next month already has any static row.
func StaticCopies(txs []Tx, today time.Time) ([]Tx, error) {
	today = Civil(today)
	next := AddMonth(time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC))
	var n int
	for _, t := range txs {
		if t.Type == "s" && sameMonth(Civil(t.Date), next) {
			n++
		}
	}
	if n > 0 {
		return nil, StaticExistsError{Count: n}
	}
	var out []Tx
	sorted := append([]Tx(nil), txs...)
	sortTx(sorted)
	for _, t := range sorted {
		if t.Type != "s" || !sameMonth(Civil(t.Date), today) {
			continue
		}
		t.ID = 0
		t.Date = AddMonth(t.Date)
		out = append(out, t)
	}
	return out, nil
}

func sortTx(rows []Tx) {
	for i := 1; i < len(rows); i++ {
		j := i
		for j > 0 && lessTx(rows[j], rows[j-1]) {
			rows[j], rows[j-1] = rows[j-1], rows[j]
			j--
		}
	}
}

func lessTx(a, b Tx) bool {
	if !a.Date.Equal(b.Date) {
		return a.Date.Before(b.Date)
	}
	return a.ID < b.ID
}

func sortMonths(ms []Month) {
	for i := 1; i < len(ms); i++ {
		j := i
		for j > 0 && monthAfter(ms[j], ms[j-1]) {
			ms[j], ms[j-1] = ms[j-1], ms[j]
			j--
		}
	}
}

func monthAfter(a, b Month) bool {
	if a.Year != b.Year {
		return a.Year > b.Year
	}
	return a.Month > b.Month
}
