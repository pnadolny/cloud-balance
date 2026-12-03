// Package web serves the ledger screens.
package web

import (
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"cloud-balance/internal/ledger"
	"cloud-balance/internal/money"
	"cloud-balance/internal/store"
)

//go:embed templates static
var assets embed.FS

// Server renders the ledger from a Store.
type Server struct {
	Store *store.Store
	// Now overrides the clock in tests. Nil means time.Now.
	Now  func() time.Time
	tmpl *template.Template
}

// New parses the page templates.
func New(st *store.Store) (*Server, error) {
	tmpl, err := template.ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{Store: st, tmpl: tmpl}, nil
}

// Handler is the HTTP routes.
func (s *Server) Handler() http.Handler {
	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	mux.HandleFunc("GET /{$}", s.transactions)
	mux.HandleFunc("GET /cashflow", s.cashflow)
	mux.HandleFunc("GET /payees", s.payees)
	mux.HandleFunc("GET /transactions/new", s.newTransaction)
	mux.HandleFunc("POST /transactions", s.createTransaction)
	mux.HandleFunc("GET /transactions/{id}/edit", s.editTransaction)
	mux.HandleFunc("POST /transactions/{id}", s.updateTransaction)
	mux.HandleFunc("GET /transactions/{id}/delete", s.confirmDeleteTransaction)
	mux.HandleFunc("POST /transactions/{id}/delete", s.deleteTransaction)
	mux.HandleFunc("POST /transactions/{id}/copy", s.copyTransaction)
	mux.HandleFunc("POST /transactions/{id}/copy-next", s.copyTransactionNext)
	mux.HandleFunc("POST /transactions/copy-static", s.copyStatic)
	mux.HandleFunc("GET /payees/new", s.newPayee)
	mux.HandleFunc("POST /payees", s.createPayee)
	mux.HandleFunc("GET /payees/edit", s.editPayee)
	mux.HandleFunc("POST /payees/update", s.updatePayee)
	mux.HandleFunc("GET /payees/delete", s.confirmDeletePayee)
	mux.HandleFunc("POST /payees/delete", s.deletePayee)
	return mux
}

type txRow struct {
	ID          int64
	Date        string
	ISO         string
	Payee       string
	Type        string
	TypeLabel   string
	Amount      string
	AmountClass string
	Balance     string
	Memo        string
	IsToday     bool
}

type monthRow struct {
	Label         string
	Income        string
	Static        string
	Discretionary string
	Future        string
	Other         string
	Total         string
	Current       bool
}

type payeeRow struct {
	Name      string
	Type      string
	TypeLabel string
	ThisMonth string
	Total     string
}

type txForm struct {
	Title   string
	Action  string
	Amount  string
	Date    string
	Payee   string
	Memo    string
	Editing bool
	Options []store.Payee
	Error   string
}

type payeeForm struct {
	Title   string
	Action  string
	Name    string
	Type    string
	Editing bool
	Error   string
}

type confirm struct {
	Prompt string
	Action string
	Name   string
	Back   string
}

type viewData struct {
	Kind          string
	Tab           string
	Today         string
	TodaysBalance string
	BalanceBefore string
	ShowBefore    bool
	TxCount       int
	PayeeCount    int
	Notice        string
	Problem       string
	Search        bool
	PayeeQuery    string
	MonthQuery    string
	NextMonth     string
	MonthName     string
	Empty         string
	Rows          []txRow
	Months        []monthRow
	PayeeRows     []payeeRow
	PayeeHistory  map[string][]historyPoint
	Form          txForm
	PayeeForm     payeeForm
	Confirm       confirm
}

type loaded struct {
	Payees []store.Payee
	Txs    []store.Transaction
	View   ledger.View
	Today  time.Time
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) load() (loaded, error) {
	payees, err := s.Store.ListPayees()
	if err != nil {
		return loaded{}, err
	}
	txs, err := s.Store.ListTransactions()
	if err != nil {
		return loaded{}, err
	}
	today := ledger.Civil(s.now())
	return loaded{
		Payees: payees,
		Txs:    txs,
		View:   ledger.Running(toLedger(txs), today),
		Today:  today,
	}, nil
}

func toLedger(txs []store.Transaction) []ledger.Tx {
	out := make([]ledger.Tx, len(txs))
	for i, t := range txs {
		out[i] = ledger.Tx{ID: t.ID, Payee: t.Payee, Type: t.Type, Date: t.Date, Amount: t.Amount, Memo: t.Memo}
	}
	return out
}

func (s *Server) page(r *http.Request, kind, tab string) (viewData, loaded, error) {
	ld, err := s.load()
	if err != nil {
		return viewData{}, loaded{}, err
	}
	next := ledger.AddMonth(time.Date(ld.Today.Year(), ld.Today.Month(), 1, 0, 0, 0, 0, time.UTC))
	data := viewData{
		Kind:          kind,
		Tab:           tab,
		Today:         ld.Today.Format("01/02/2006"),
		TodaysBalance: money.FormatUSD(ld.View.TodaysBalance),
		BalanceBefore: money.FormatUSD(ld.View.BalanceBeforeIncome),
		ShowBefore:    ld.View.BalanceBeforeIncome != 0,
		TxCount:       len(ld.Txs),
		PayeeCount:    len(ld.Payees),
		Notice:        r.URL.Query().Get("notice"),
		Problem:       r.URL.Query().Get("err"),
		NextMonth:     next.Format("January"),
		MonthName:     ld.Today.Format("January"),
	}
	return data, ld, nil
}

func (s *Server) render(w http.ResponseWriter, data viewData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, "page", data); err != nil {
		log.Printf("render: %v", err)
	}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	log.Printf("request: %v", err)
	http.Error(w, "Something went wrong.", http.StatusInternalServerError)
}

func redirect(w http.ResponseWriter, r *http.Request, path, notice, problem string) {
	u, _ := url.Parse(path)
	q := u.Query()
	if notice != "" {
		q.Set("notice", notice)
	}
	if problem != "" {
		q.Set("err", problem)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

func (s *Server) transactions(w http.ResponseWriter, r *http.Request) {
	data, ld, err := s.page(r, "transactions", "transactions")
	if err != nil {
		s.fail(w, err)
		return
	}
	q := r.URL.Query()
	data.Search = q.Get("search") == "1"
	data.PayeeQuery = q.Get("payee")
	data.MonthQuery = q.Get("month")
	data.Rows = filterRows(txRows(ld.View), data.PayeeQuery, data.MonthQuery)
	if len(ld.Txs) == 0 {
		data.Empty = "No transactions yet."
	} else {
		data.Empty = "No transactions match."
	}
	s.render(w, data)
}

func amountClass(cents int64) string {
	if cents > 0 {
		return "amount-pos"
	}
	if cents < 0 {
		return "amount-neg"
	}
	return ""
}

func txRows(view ledger.View) []txRow {
	rows := make([]txRow, len(view.Rows))
	for i, row := range view.Rows {
		rows[i] = txRow{
			ID:          row.ID,
			Date:        row.Date.Format("01/02/2006"),
			ISO:         row.Date.Format("2006-01-02"),
			Payee:       row.Payee,
			Type:        row.Type,
			TypeLabel:   strings.ToUpper(row.Type),
			Amount:      money.FormatUSD(row.Amount),
			AmountClass: amountClass(row.Amount),
			Balance:     money.FormatUSD(row.Balance),
			Memo:        row.Memo,
			IsToday:     row.IsToday,
		}
	}
	return rows
}

func filterRows(rows []txRow, payee, month string) []txRow {
	payee = strings.ToLower(strings.TrimSpace(payee))
	month = strings.TrimSpace(month)
	if payee == "" && month == "" {
		return rows
	}
	var out []txRow
	for _, row := range rows {
		if payee != "" && !strings.Contains(strings.ToLower(row.Payee), payee) {
			continue
		}
		if month != "" && !strings.HasPrefix(row.ISO, month) {
			continue
		}
		out = append(out, row)
	}
	return out
}

func (s *Server) cashflow(w http.ResponseWriter, r *http.Request) {
	data, ld, err := s.page(r, "cash", "cash")
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, m := range ledger.CashFlow(toLedger(ld.Txs), ld.Today) {
		data.Months = append(data.Months, monthRow{
			Label:         m.Label(),
			Income:        money.FormatUSD(m.Income),
			Static:        money.FormatUSD(m.Static),
			Discretionary: money.FormatUSD(m.Discretionary),
			Future:        money.FormatUSD(m.Future),
			Other:         money.FormatUSD(m.Other),
			Total:         money.FormatUSD(m.Total),
			Current:       m.Current,
		})
	}
	s.render(w, data)
}

func (s *Server) payees(w http.ResponseWriter, r *http.Request) {
	data, ld, err := s.page(r, "payees", "payees")
	if err != nil {
		s.fail(w, err)
		return
	}
	data.PayeeRows = payeeTotals(ld.Payees, ld.Txs, ld.Today)
	data.PayeeHistory = payeeHistories(ld.Txs)
	s.render(w, data)
}

// historyPoint is one month in a payee graph. Cents and Count are zero when
// that month falls between the first and last transaction but has none.
type historyPoint struct {
	Label string `json:"label"`
	Cents int64  `json:"cents"`
	Count int    `json:"count"`
}

type yearMonth struct {
	y int
	m time.Month
}

func (a yearMonth) before(b yearMonth) bool {
	return a.y < b.y || (a.y == b.y && a.m < b.m)
}

func (a yearMonth) next() yearMonth {
	if a.m == 12 {
		return yearMonth{a.y + 1, 1}
	}
	return yearMonth{a.y, a.m + 1}
}

// payeeHistories buckets each payee by calendar month.
// The series runs from that payee's first transaction month through its last.
// Months in between with no activity stay in the series as zero.
func payeeHistories(txs []store.Transaction) map[string][]historyPoint {
	type bucket struct {
		cents int64
		count int
	}
	by := map[string]map[yearMonth]bucket{}
	first := map[string]yearMonth{}
	last := map[string]yearMonth{}
	for _, t := range txs {
		d := ledger.Civil(t.Date)
		k := yearMonth{d.Year(), d.Month()}
		months := by[t.Payee]
		if months == nil {
			months = map[yearMonth]bucket{}
			by[t.Payee] = months
			first[t.Payee] = k
			last[t.Payee] = k
		}
		b := months[k]
		b.cents += t.Amount
		b.count++
		months[k] = b
		if k.before(first[t.Payee]) {
			first[t.Payee] = k
		}
		if last[t.Payee].before(k) {
			last[t.Payee] = k
		}
	}
	out := make(map[string][]historyPoint, len(by))
	for name, months := range by {
		start, end := first[name], last[name]
		pts := make([]historyPoint, 0, 16)
		for k, n := start, 0; n < 600; k, n = k.next(), n+1 {
			b := months[k]
			pts = append(pts, historyPoint{
				Label: time.Date(k.y, k.m, 1, 0, 0, 0, 0, time.UTC).Format("Jan 2006"),
				Cents: b.cents,
				Count: b.count,
			})
			if k == end {
				break
			}
		}
		out[name] = pts
	}
	return out
}

func payeeTotals(payees []store.Payee, txs []store.Transaction, today time.Time) []payeeRow {
	type sum struct{ month, total int64 }
	by := map[string]sum{}
	for _, t := range txs {
		s := by[t.Payee]
		s.total += t.Amount
		d := ledger.Civil(t.Date)
		if d.Year() == today.Year() && d.Month() == today.Month() {
			s.month += t.Amount
		}
		by[t.Payee] = s
	}
	rows := make([]payeeRow, len(payees))
	for i, p := range payees {
		s := by[p.Name]
		rows[i] = payeeRow{
			Name:      p.Name,
			Type:      p.Type,
			TypeLabel: strings.ToUpper(p.Type),
			ThisMonth: money.FormatUSD(s.month),
			Total:     money.FormatUSD(s.total),
		}
	}
	return rows
}

func (s *Server) newTransaction(w http.ResponseWriter, r *http.Request) {
	data, ld, err := s.page(r, "txform", "transactions")
	if err != nil {
		s.fail(w, err)
		return
	}
	data.Form = txForm{
		Title:   "Transaction",
		Action:  "/transactions",
		Date:    ld.Today.Format("2006-01-02"),
		Options: ld.Payees,
	}
	s.render(w, data)
}

func (s *Server) createTransaction(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	t, msg := readTransaction(r, 0)
	if msg != "" {
		s.txFormError(w, r, txForm{Title: "Transaction", Action: "/transactions"}, msg)
		return
	}
	if _, err := s.Store.CreateTransaction(t); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.txFormError(w, r, txForm{Title: "Transaction", Action: "/transactions", Amount: r.Form.Get("amount"), Date: r.Form.Get("date"), Payee: r.Form.Get("payee"), Memo: r.Form.Get("memo")}, "Choose a payee.")
			return
		}
		s.fail(w, err)
		return
	}
	redirect(w, r, "/", "Saved", "")
}

func (s *Server) editTransaction(w http.ResponseWriter, r *http.Request) {
	id, ok := s.txID(w, r)
	if !ok {
		return
	}
	t, err := s.Store.GetTransaction(id)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	data, _, err := s.page(r, "txform", "transactions")
	if err != nil {
		s.fail(w, err)
		return
	}
	data.Form = txForm{
		Title:   "Transaction",
		Action:  fmt.Sprintf("/transactions/%d", id),
		Amount:  money.InputValue(t.Amount),
		Date:    t.Date.Format("2006-01-02"),
		Payee:   t.Payee,
		Memo:    t.Memo,
		Editing: true,
	}
	s.render(w, data)
}

func (s *Server) updateTransaction(w http.ResponseWriter, r *http.Request) {
	id, ok := s.txID(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	t, msg := readTransaction(r, id)
	if msg != "" {
		existing, err := s.Store.GetTransaction(id)
		if err != nil {
			s.fail(w, err)
			return
		}
		s.txFormError(w, r, txForm{
			Title: "Transaction", Action: fmt.Sprintf("/transactions/%d", id),
			Payee: existing.Payee, Editing: true,
		}, msg)
		return
	}
	if err := s.Store.UpdateTransaction(t); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		s.fail(w, err)
		return
	}
	redirect(w, r, "/", "Saved", "")
}

func (s *Server) txFormError(w http.ResponseWriter, r *http.Request, form txForm, msg string) {
	data, ld, err := s.page(r, "txform", "transactions")
	if err != nil {
		s.fail(w, err)
		return
	}
	form.Error = msg
	form.Amount = r.Form.Get("amount")
	form.Date = r.Form.Get("date")
	if form.Date == "" {
		form.Date = ld.Today.Format("2006-01-02")
	}
	if !form.Editing {
		form.Payee = r.Form.Get("payee")
		form.Options = ld.Payees
	}
	form.Memo = r.Form.Get("memo")
	data.Form = form
	w.WriteHeader(http.StatusBadRequest)
	s.render(w, data)
}

func readTransaction(r *http.Request, id int64) (store.Transaction, string) {
	amount, err := money.ParseDollars(r.Form.Get("amount"))
	if err != nil {
		return store.Transaction{}, err.Error()
	}
	date, err := store.ParseDate(r.Form.Get("date"))
	if err != nil {
		return store.Transaction{}, err.Error()
	}
	payee := strings.TrimSpace(r.Form.Get("payee"))
	if id == 0 && payee == "" {
		return store.Transaction{}, "Choose a payee."
	}
	return store.Transaction{
		ID:     id,
		Payee:  payee,
		Date:   date,
		Amount: amount,
		Memo:   strings.TrimSpace(r.Form.Get("memo")),
	}, ""
}

func (s *Server) confirmDeleteTransaction(w http.ResponseWriter, r *http.Request) {
	id, ok := s.txID(w, r)
	if !ok {
		return
	}
	if _, err := s.Store.GetTransaction(id); errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		s.fail(w, err)
		return
	}
	data, _, err := s.page(r, "confirm", "transactions")
	if err != nil {
		s.fail(w, err)
		return
	}
	data.Confirm = confirm{
		Prompt: "Delete this transaction?",
		Action: fmt.Sprintf("/transactions/%d/delete", id),
		Back:   "/",
	}
	s.render(w, data)
}

func (s *Server) deleteTransaction(w http.ResponseWriter, r *http.Request) {
	id, ok := s.txID(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteTransaction(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		s.fail(w, err)
		return
	}
	redirect(w, r, "/", "Deleted", "")
}

func (s *Server) copyTransaction(w http.ResponseWriter, r *http.Request) {
	s.copy(w, r, false)
}

func (s *Server) copyTransactionNext(w http.ResponseWriter, r *http.Request) {
	s.copy(w, r, true)
}

func (s *Server) copy(w http.ResponseWriter, r *http.Request, next bool) {
	id, ok := s.txID(w, r)
	if !ok {
		return
	}
	if _, err := s.Store.CopyTransaction(id, next); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		s.fail(w, err)
		return
	}
	redirect(w, r, "/", "Copied", "")
}

func (s *Server) copyStatic(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.CopyStaticForward(ledger.Civil(s.now()))
	if err != nil {
		var exists ledger.StaticExistsError
		if errors.As(err, &exists) {
			redirect(w, r, "/", "", exists.Error())
			return
		}
		s.fail(w, err)
		return
	}
	if n == 0 {
		redirect(w, r, "/", "No static transactions this month", "")
		return
	}
	today := ledger.Civil(s.now())
	next := ledger.AddMonth(time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC))
	noun := "transactions"
	if n == 1 {
		noun = "transaction"
	}
	redirect(w, r, "/", fmt.Sprintf("Copied %d static %s to %s", n, noun, next.Format("January")), "")
}

func (s *Server) newPayee(w http.ResponseWriter, r *http.Request) {
	data, _, err := s.page(r, "payeeform", "payees")
	if err != nil {
		s.fail(w, err)
		return
	}
	data.PayeeForm = payeeForm{Title: "Payee", Action: "/payees"}
	s.render(w, data)
}

func (s *Server) createPayee(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	p, msg := readPayee(r)
	if msg != "" {
		s.payeeFormError(w, r, payeeForm{Title: "Payee", Action: "/payees"}, msg)
		return
	}
	if err := s.Store.CreatePayee(p); err != nil {
		if errors.Is(err, store.ErrExists) {
			s.payeeFormError(w, r, payeeForm{Title: "Payee", Action: "/payees"}, "A payee with that name already exists.")
			return
		}
		s.fail(w, err)
		return
	}
	redirect(w, r, "/payees", "Saved", "")
}

func (s *Server) editPayee(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	p, err := s.Store.GetPayee(name)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	data, _, err := s.page(r, "payeeform", "payees")
	if err != nil {
		s.fail(w, err)
		return
	}
	data.PayeeForm = payeeForm{Title: "Payee", Action: "/payees/update", Name: p.Name, Type: p.Type, Editing: true}
	s.render(w, data)
}

func (s *Server) updatePayee(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	p, msg := readPayee(r)
	if msg != "" {
		s.payeeFormError(w, r, payeeForm{Title: "Payee", Action: "/payees/update", Editing: true}, msg)
		return
	}
	existing, err := s.Store.GetPayee(p.Name)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.Store.UpdatePayee(p.Name, p.Type, existing.Description); err != nil {
		s.fail(w, err)
		return
	}
	redirect(w, r, "/payees", "Saved", "")
}

func (s *Server) payeeFormError(w http.ResponseWriter, r *http.Request, form payeeForm, msg string) {
	data, _, err := s.page(r, "payeeform", "payees")
	if err != nil {
		s.fail(w, err)
		return
	}
	form.Error = msg
	form.Name = r.Form.Get("name")
	form.Type = r.Form.Get("type")
	data.PayeeForm = form
	w.WriteHeader(http.StatusBadRequest)
	s.render(w, data)
}

func readPayee(r *http.Request) (store.Payee, string) {
	name := strings.TrimSpace(r.Form.Get("name"))
	typ := r.Form.Get("type")
	if name == "" {
		return store.Payee{}, "Name is required."
	}
	switch typ {
	case "i", "s", "d", "f", "o":
	default:
		return store.Payee{}, "Choose a type."
	}
	return store.Payee{Name: name, Type: typ}, ""
}

func (s *Server) confirmDeletePayee(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if _, err := s.Store.GetPayee(name); errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		s.fail(w, err)
		return
	}
	data, _, err := s.page(r, "confirm", "payees")
	if err != nil {
		s.fail(w, err)
		return
	}
	data.Confirm = confirm{
		Prompt: "Delete payee " + name + "?",
		Action: "/payees/delete",
		Name:   name,
		Back:   "/payees",
	}
	s.render(w, data)
}

func (s *Server) deletePayee(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	name := r.Form.Get("name")
	if err := s.Store.DeletePayee(name); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, store.ErrInUse) {
			redirect(w, r, "/payees", "", err.Error())
			return
		}
		s.fail(w, err)
		return
	}
	redirect(w, r, "/payees", "Deleted", "")
}

func (s *Server) txID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}
