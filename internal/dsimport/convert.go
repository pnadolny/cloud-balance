// Package dsimport turns a Cloud Datastore read into ledger rows.
// It does not talk to Google. cmd/import does that.
package dsimport

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"cloud-balance/internal/ledger"
	"cloud-balance/internal/money"
	"cloud-balance/internal/store"
)

// PayeeIn is one Datastore Payee.
type PayeeIn struct {
	Name        string
	Type        string
	Description string
}

// TxIn is one Datastore Transaction. Amount is dollars, as stored.
type TxIn struct {
	ID         int64
	ParentName string
	PayeeProp  string
	Date       time.Time
	HasDate    bool
	Amount     float64
	HasAmount  bool
	Memo       string
}

// NamespaceCount is how many account payees a namespace holds.
type NamespaceCount struct {
	ID     string
	Payees int
}

// Result is the SQLite write plus the exceptions to show the user.
type Result struct {
	Payees     []store.Payee
	Txs        []store.Transaction
	Coerced    []string
	Mismatches []string
	Skipped    []string
	// SourceDollars is the sum of the dollar amounts that were imported.
	SourceDollars float64
	Cents         int64
}

// ChooseNamespace picks the Datastore namespace that holds the ledger.
// A non-empty flag wins. Otherwise the only namespace with payees is used.
func ChooseNamespace(counts []NamespaceCount, flag string) (string, error) {
	flag = strings.TrimSpace(flag)
	if flag == "(default)" {
		return "", nil
	}
	if flag != "" {
		return flag, nil
	}
	var hit []NamespaceCount
	for _, c := range counts {
		if c.Payees > 0 {
			hit = append(hit, c)
		}
	}
	switch len(hit) {
	case 0:
		return "", fmt.Errorf("no payees found under ACCOUNT/DEFAULT_ACCOUNT in any namespace")
	case 1:
		return hit[0].ID, nil
	default:
		sort.Slice(hit, func(i, j int) bool { return hit[i].ID < hit[j].ID })
		var b strings.Builder
		b.WriteString("more than one namespace has payees; pass -namespace:\n")
		for _, c := range hit {
			fmt.Fprintf(&b, "  %s (%d payees)\n", namespaceLabel(c.ID), c.Payees)
		}
		return "", fmt.Errorf("%s", strings.TrimRight(b.String(), "\n"))
	}
}

func namespaceLabel(id string) string {
	if id == "" {
		return "(default)"
	}
	return id
}

// Convert maps Datastore rows onto the SQLite schema.
func Convert(payees []PayeeIn, txs []TxIn) Result {
	var r Result
	names := map[string]struct{}{}
	for _, p := range payees {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			r.Skipped = append(r.Skipped, "payee with an empty name")
			continue
		}
		typ := strings.ToLower(strings.TrimSpace(p.Type))
		switch typ {
		case "i", "s", "d", "f", "o":
		default:
			r.Coerced = append(r.Coerced, fmt.Sprintf("%s (was %q)", name, p.Type))
			typ = "o"
		}
		if _, ok := names[name]; ok {
			r.Skipped = append(r.Skipped, fmt.Sprintf("duplicate payee %q", name))
			continue
		}
		names[name] = struct{}{}
		r.Payees = append(r.Payees, store.Payee{Name: name, Type: typ, Description: p.Description})
	}

	for _, t := range txs {
		if t.ID <= 0 {
			r.Skipped = append(r.Skipped, fmt.Sprintf("transaction %d: missing id", t.ID))
			continue
		}
		parent := strings.TrimSpace(t.ParentName)
		if parent == "" {
			r.Skipped = append(r.Skipped, fmt.Sprintf("transaction %d: no parent payee", t.ID))
			continue
		}
		if _, ok := names[parent]; !ok {
			r.Skipped = append(r.Skipped, fmt.Sprintf("transaction %d: payee %q was not imported", t.ID, parent))
			continue
		}
		if !t.HasDate || t.Date.IsZero() {
			r.Skipped = append(r.Skipped, fmt.Sprintf("transaction %d: no date", t.ID))
			continue
		}
		if !t.HasAmount {
			r.Skipped = append(r.Skipped, fmt.Sprintf("transaction %d: no amount", t.ID))
			continue
		}
		prop := strings.TrimSpace(t.PayeeProp)
		if prop != "" && prop != parent {
			r.Mismatches = append(r.Mismatches, fmt.Sprintf("transaction %d: property %q, parent %q (used parent)", t.ID, prop, parent))
		}
		cents := money.DollarsToCents(t.Amount)
		r.Txs = append(r.Txs, store.Transaction{
			ID:     t.ID,
			Payee:  parent,
			Date:   ledger.Civil(t.Date.UTC()),
			Amount: cents,
			Memo:   cleanMemo(t.Memo),
		})
		r.SourceDollars += t.Amount
		r.Cents += cents
	}
	return r
}

// cleanMemo drops the literal "undefined" the old client wrote when a transaction had no memo.
func cleanMemo(s string) string {
	s = strings.TrimSpace(s)
	if s == "undefined" {
		return ""
	}
	return s
}

// ReportText is the human check printed after a write.
func ReportText(namespace string, sourcePayees, sourceTxs int, r Result, writtenPayees, writtenTxs int, writtenCents int64, min, max, dbPath string) string {
	var b strings.Builder
	if len(r.Skipped) > 0 {
		b.WriteString("WARNING: some rows were skipped\n")
	}
	fmt.Fprintf(&b, "namespace: %s\n", namespace)
	fmt.Fprintf(&b, "payees: %d source, %d written\n", sourcePayees, writtenPayees)
	fmt.Fprintf(&b, "transactions: %d source, %d written, %d skipped\n", sourceTxs, writtenTxs, len(r.Skipped))
	fmt.Fprintf(&b, "amount: source $%.2f, sqlite %d cents\n", r.SourceDollars, writtenCents)
	if min != "" {
		fmt.Fprintf(&b, "dates: %s .. %s\n", min, max)
	}
	writeList(&b, "coerced to other:", r.Coerced)
	writeList(&b, "skipped:", r.Skipped)
	writeList(&b, "mismatched payee name:", r.Mismatches)
	fmt.Fprintf(&b, "database: %s\n", dbPath)
	if writtenPayees != len(r.Payees) || writtenTxs != len(r.Txs) || writtenCents != r.Cents {
		b.WriteString("ERROR: sqlite totals do not match the converted rows\n")
	}
	return b.String()
}

func writeList(b *strings.Builder, title string, items []string) {
	if len(items) == 0 {
		return
	}
	b.WriteString(title)
	b.WriteByte('\n')
	for _, item := range items {
		b.WriteString("  - ")
		b.WriteString(item)
		b.WriteByte('\n')
	}
}
