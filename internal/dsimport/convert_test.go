package dsimport

import (
	"strings"
	"testing"
	"time"
)

func TestChooseNamespace(t *testing.T) {
	counts := []NamespaceCount{{ID: "1", Payees: 0}, {ID: "99", Payees: 4}, {ID: "", Payees: 0}}
	got, err := ChooseNamespace(counts, "")
	if err != nil || got != "99" {
		t.Fatalf("got %q %v", got, err)
	}
	got, err = ChooseNamespace(counts, " 7 ")
	if err != nil || got != "7" {
		t.Fatalf("flag got %q %v", got, err)
	}
	got, err = ChooseNamespace([]NamespaceCount{{ID: "", Payees: 2}}, "")
	if err != nil || got != "" {
		t.Fatalf("default namespace got %q %v", got, err)
	}
	got, err = ChooseNamespace(counts, "(default)")
	if err != nil || got != "" {
		t.Fatalf("forced default got %q %v", got, err)
	}
	_, err = ChooseNamespace([]NamespaceCount{{ID: "1", Payees: 2}, {ID: "2", Payees: 3}}, "")
	if err == nil || !strings.Contains(err.Error(), "-namespace") {
		t.Fatal(err)
	}
	_, err = ChooseNamespace(nil, "")
	if err == nil {
		t.Fatal("expected empty error")
	}
}

func TestConvert(t *testing.T) {
	when := time.Date(2016, 3, 15, 6, 0, 0, 0, time.UTC)
	r := Convert(
		[]PayeeIn{
			{Name: " Rent ", Type: "S", Description: "apt"},
			{Name: "Mystery", Type: ""},
			{Name: " ", Type: "i"},
		},
		[]TxIn{
			{ID: 10, ParentName: "Rent", PayeeProp: "Old", Date: when, HasDate: true, Amount: 10.10, HasAmount: true, Memo: "note"},
			{ID: 11, ParentName: "Gone", Date: when, HasDate: true, Amount: 1, HasAmount: true},
			{ID: 12, ParentName: "Rent", HasAmount: true, Amount: 5},
			{ID: 13, ParentName: "Mystery", Date: when, HasDate: true, Amount: -1.23, HasAmount: true},
		},
	)
	if len(r.Payees) != 2 {
		t.Fatalf("payees %+v", r.Payees)
	}
	if r.Payees[0].Name != "Rent" || r.Payees[0].Type != "s" || r.Payees[0].Description != "apt" {
		t.Fatalf("rent %+v", r.Payees[0])
	}
	if r.Payees[1].Type != "o" || len(r.Coerced) != 1 {
		t.Fatalf("coerced %+v type %s", r.Coerced, r.Payees[1].Type)
	}
	if len(r.Txs) != 2 {
		t.Fatalf("txs %+v skipped %v", r.Txs, r.Skipped)
	}
	if r.Txs[0].ID != 10 || r.Txs[0].Amount != 1010 || r.Txs[0].Memo != "note" || r.Txs[0].Payee != "Rent" {
		t.Fatalf("tx0 %+v", r.Txs[0])
	}
	if r.Txs[0].Date.Format("2006-01-02") != "2016-03-15" {
		t.Fatalf("date %s", r.Txs[0].Date)
	}
	if r.Txs[1].Amount != -123 {
		t.Fatalf("tx1 %+v", r.Txs[1])
	}
	if len(r.Mismatches) != 1 || len(r.Skipped) != 3 {
		t.Fatalf("mismatches %v skipped %v", r.Mismatches, r.Skipped)
	}
	if r.Cents != 1010-123 {
		t.Fatalf("cents %d", r.Cents)
	}
}

func TestConvertDropsUndefinedMemo(t *testing.T) {
	when := time.Date(2027, 1, 29, 6, 0, 0, 0, time.UTC)
	r := Convert(
		[]PayeeIn{{Name: "Kenneth L. Maun", Type: "o"}},
		[]TxIn{{
			ID: 1, ParentName: "Kenneth L. Maun", Date: when, HasDate: true,
			Amount: -5754.79, HasAmount: true, Memo: "undefined",
		}},
	)
	if len(r.Txs) != 1 || r.Txs[0].Memo != "" {
		t.Fatalf("%+v", r.Txs)
	}
}

func TestReportMismatch(t *testing.T) {
	text := ReportText("99", 1, 1, Result{Cents: 10}, 1, 0, 10, "", "", "data/x.db")
	if !strings.Contains(text, "ERROR") || !strings.Contains(text, "namespace: 99") {
		t.Fatalf("%s", text)
	}
}
