package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cloud-balance/internal/store"
)

func newTest(t *testing.T) *httptest.Server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv, err := New(st)
	if err != nil {
		t.Fatal(err)
	}
	srv.Now = func() time.Time { return time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC) }
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func post(t *testing.T, base, path string, vals url.Values) string {
	t.Helper()
	resp, err := http.PostForm(base+path, vals)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode >= 400 {
		t.Fatalf("POST %s: %d\n%s", path, resp.StatusCode, body)
	}
	return string(body)
}

func get(t *testing.T, raw string) string {
	t.Helper()
	resp, err := http.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode >= 400 {
		t.Fatalf("GET %s: %d\n%s", raw, resp.StatusCode, body)
	}
	return string(body)
}

func TestLedgerScreens(t *testing.T) {
	ts := newTest(t)
	post(t, ts.URL, "/payees", url.Values{"name": {"Paycheck"}, "type": {"i"}})
	post(t, ts.URL, "/payees", url.Values{"name": {"Rent"}, "type": {"s"}})
	post(t, ts.URL, "/payees", url.Values{"name": {"Groceries"}, "type": {"d"}})
	post(t, ts.URL, "/transactions", url.Values{"payee": {"Paycheck"}, "amount": {"2000"}, "date": {"2026-03-01"}})
	post(t, ts.URL, "/transactions", url.Values{"payee": {"Rent"}, "amount": {"-400"}, "date": {"2026-03-10"}, "memo": {"march rent"}})
	post(t, ts.URL, "/transactions", url.Values{"payee": {"Groceries"}, "amount": {"-25"}, "date": {"2026-03-20"}})
	post(t, ts.URL, "/transactions", url.Values{"payee": {"Paycheck"}, "amount": {"2000"}, "date": {"2026-04-01"}})

	home := get(t, ts.URL+"/")
	for _, want := range []string{"$1,600.00", "$1,575.00", "03/15/2026", "march rent", "Transactions (4)", `class="amount-pos">$2,000.00`, `class="amount-neg">-$400.00`} {
		if !strings.Contains(home, want) {
			t.Errorf("home missing %q", want)
		}
	}
	if bal := rowBalance(home, "03/10/2026"); bal != "$1,600.00" {
		t.Errorf("rent running balance = %q, want $1,600.00", bal)
	}

	// Search filters the table and leaves the full running balance on the rent row.
	filtered := get(t, ts.URL+"/?search=1&payee=rent")
	if strings.Contains(filtered, "Paycheck") || strings.Contains(filtered, "Groceries") {
		t.Fatalf("search leaked other payees:\n%s", filtered)
	}
	if bal := rowBalance(filtered, "03/10/2026"); bal != "$1,600.00" {
		t.Fatalf("filtered rent balance = %q", bal)
	}

	flow := get(t, ts.URL+"/cashflow")
	if !strings.Contains(flow, "Mar 2026") || !strings.Contains(flow, "Apr 2026") || !strings.Contains(flow, "$1,575.00") {
		t.Fatalf("cash flow:\n%s", flow)
	}

	payees := get(t, ts.URL+"/payees")
	if !strings.Contains(payees, "Rent") || !strings.Contains(payees, "-$400.00") || !strings.Contains(payees, ">Graph<") {
		t.Fatalf("payees:\n%s", payees)
	}
	if !strings.Contains(payees, `"Rent":[{"label":"Mar 2026","cents":-40000,"count":1}]`) {
		t.Fatalf("rent history:\n%s", payees)
	}
	if !strings.Contains(payees, `"Paycheck":[{"label":"Mar 2026","cents":200000,"count":1},{"label":"Apr 2026","cents":200000,"count":1}]`) {
		t.Fatalf("paycheck history:\n%s", payees)
	}
	if !strings.Contains(get(t, ts.URL+"/static/payee-graph.js"), "showModal") {
		t.Fatal("graph script")
	}

	blocked := post(t, ts.URL, "/payees/delete", url.Values{"name": {"Rent"}})
	if !strings.Contains(blocked, "transactions associated") {
		t.Fatalf("delete payee in use:\n%s", blocked)
	}

	copied := post(t, ts.URL, "/transactions/copy-static", nil)
	if !strings.Contains(copied, "Copied 1 static transaction to April") || !strings.Contains(copied, "04/10/2026") {
		t.Fatalf("copy static:\n%s", copied)
	}
	again := post(t, ts.URL, "/transactions/copy-static", nil)
	if !strings.Contains(again, "already exist") {
		t.Fatalf("second copy:\n%s", again)
	}

	edited := post(t, ts.URL, "/transactions/2", url.Values{"amount": {"-900"}, "date": {"2026-03-10"}, "memo": {"edited rent"}})
	if !strings.Contains(edited, "edited rent") {
		t.Fatalf("edit:\n%s", edited)
	}

	// Confirm does not delete. Posting does.
	ask := get(t, ts.URL+"/transactions/2/delete")
	if !strings.Contains(ask, "Delete this transaction?") {
		t.Fatal(ask)
	}
	if !strings.Contains(get(t, ts.URL+"/"), "edited rent") {
		t.Fatal("confirm page deleted the row")
	}
	gone := post(t, ts.URL, "/transactions/2/delete", nil)
	if strings.Contains(gone, "edited rent") {
		t.Fatal("transaction still listed")
	}
	if !strings.Contains(gone, ">Deleted<") || !strings.Contains(gone, "history.replaceState") {
		t.Fatal("delete notice is not a flash that clears the address")
	}
	// The April copy is the other rent row. Ids: 1 paycheck, 2 rent (deleted), 3 groceries, 4 april paycheck, 5 april rent.
	post(t, ts.URL, "/transactions/5/delete", nil)
	deleted := post(t, ts.URL, "/payees/delete", url.Values{"name": {"Rent"}})
	if strings.Contains(deleted, "Rent") {
		t.Fatalf("payee still listed:\n%s", deleted)
	}
	if !strings.Contains(deleted, "Paycheck") {
		t.Fatalf("payees page:\n%s", deleted)
	}
}

func TestPayeeHistories(t *testing.T) {
	txs := []store.Transaction{
		{Payee: "Rent", Date: time.Date(2026, 1, 10, 15, 0, 0, 0, time.Local), Amount: -100},
		{Payee: "Rent", Date: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), Amount: -250},
		{Payee: "Rent", Date: time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC), Amount: -50},
		{Payee: "Pay", Date: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC), Amount: 10},
	}
	h := payeeHistories(txs)
	rent := h["Rent"]
	if len(rent) != 3 {
		t.Fatalf("len = %d", len(rent))
	}
	if rent[0].Label != "Jan 2026" || rent[0].Cents != -100 || rent[0].Count != 1 {
		t.Fatalf("jan: %+v", rent[0])
	}
	if rent[1].Label != "Feb 2026" || rent[1].Cents != 0 || rent[1].Count != 0 {
		t.Fatalf("feb: %+v", rent[1])
	}
	if rent[2].Label != "Mar 2026" || rent[2].Cents != -300 || rent[2].Count != 2 {
		t.Fatalf("mar: %+v", rent[2])
	}
	if len(h["Pay"]) != 1 || h["Pay"][0].Label != "Dec 2025" || h["Nobody"] != nil {
		t.Fatalf("pay: %+v", h["Pay"])
	}
}

func rowBalance(page, date string) string {
	i := strings.Index(page, date)
	if i < 0 {
		return ""
	}
	chunk := page[i:]
	end := strings.Index(chunk, "</tr>")
	if end < 0 {
		return ""
	}
	chunk = chunk[:end]
	const marker = "<td"
	var cells []string
	rest := chunk
	for {
		j := strings.Index(rest, marker)
		if j < 0 {
			break
		}
		rest = rest[j+len(marker):]
		gt := strings.Index(rest, ">")
		if gt < 0 {
			break
		}
		rest = rest[gt+1:]
		k := strings.Index(rest, "</td>")
		if k < 0 {
			break
		}
		cells = append(cells, rest[:k])
		rest = rest[k:]
	}
	if len(cells) < 3 {
		return ""
	}
	return cells[2]
}

func TestRejectsFractionalCents(t *testing.T) {
	ts := newTest(t)
	post(t, ts.URL, "/payees", url.Values{"name": {"Rent"}, "type": {"s"}})
	resp, err := http.PostForm(ts.URL+"/transactions", url.Values{
		"payee": {"Rent"}, "amount": {"1.234"}, "date": {"2026-03-01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "dollars and cents") {
		t.Fatalf("status %d body %s", resp.StatusCode, body)
	}
}

func TestDuplicatePayee(t *testing.T) {
	ts := newTest(t)
	post(t, ts.URL, "/payees", url.Values{"name": {"Rent"}, "type": {"s"}})
	resp, err := http.PostForm(ts.URL+"/payees", url.Values{"name": {"Rent"}, "type": {"d"}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "already exists") {
		t.Fatalf("status %d body %s", resp.StatusCode, body)
	}
}
