// Command import copies the Cloud Datastore ledger into an empty SQLite file.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"cloud-balance/internal/dsimport"
	"cloud-balance/internal/store"

	"cloud.google.com/go/datastore"
)

func main() {
	project := flag.String("project", "mycloudbalance", "Cloud project id")
	dbPath := flag.String("db", "data/cloudbalance.db", "SQLite database file")
	namespace := flag.String("namespace", "", "Datastore namespace; (default) forces the empty namespace")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	client, err := datastore.NewClient(ctx, *project)
	if err != nil {
		log.Fatalf("datastore: %v\nrun: gcloud auth application-default login", err)
	}
	defer client.Close()

	counts, err := namespaceCounts(ctx, client)
	if err != nil {
		log.Fatal(err)
	}
	ns, err := dsimport.ChooseNamespace(counts, *namespace)
	if err != nil {
		log.Fatal(err)
	}

	payees, txs, err := load(ctx, client, ns)
	if err != nil {
		log.Fatal(err)
	}
	converted := dsimport.Convert(payees, txs)
	if len(converted.Payees) == 0 && len(converted.Txs) == 0 {
		for _, line := range converted.Skipped {
			fmt.Println("skipped:", line)
		}
		log.Fatal("nothing to import")
	}

	if err := os.MkdirAll(filepath.Dir(*dbPath), 0o755); err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	if err := st.Import(converted.Payees, converted.Txs); err != nil {
		log.Fatal(err)
	}
	sum, err := st.Summary()
	if err != nil {
		log.Fatal(err)
	}
	label := ns
	if label == "" {
		label = "(default)"
	}
	fmt.Print(dsimport.ReportText(label, len(payees), len(txs), converted, sum.Payees, sum.Transactions, sum.Cents, sum.Min, sum.Max, *dbPath))
	if sum.Payees != len(converted.Payees) || sum.Transactions != len(converted.Txs) || sum.Cents != converted.Cents {
		os.Exit(1)
	}
}

func namespaceCounts(ctx context.Context, client *datastore.Client) ([]dsimport.NamespaceCount, error) {
	keys, err := client.GetAll(ctx, datastore.NewQuery("__namespace__").KeysOnly(), nil)
	if err != nil {
		return nil, fmt.Errorf("list namespaces: %w", err)
	}
	ids := []string{""}
	seen := map[string]bool{"": true}
	for _, k := range keys {
		if k.Name == "" || seen[k.Name] {
			continue
		}
		seen[k.Name] = true
		ids = append(ids, k.Name)
	}
	var out []dsimport.NamespaceCount
	for _, id := range ids {
		n, err := countPayees(ctx, client, id)
		if err != nil {
			return nil, err
		}
		out = append(out, dsimport.NamespaceCount{ID: id, Payees: n})
	}
	return out, nil
}

func countPayees(ctx context.Context, client *datastore.Client, ns string) (int, error) {
	keys, err := client.GetAll(ctx, payeeQuery(ns).KeysOnly(), nil)
	if err != nil {
		return 0, fmt.Errorf("count payees in %q: %w", ns, err)
	}
	return len(keys), nil
}

func payeeQuery(ns string) *datastore.Query {
	return datastore.NewQuery("Payee").Namespace(ns).Ancestor(accountKey(ns))
}

func accountKey(ns string) *datastore.Key {
	k := datastore.NameKey("ACCOUNT", "DEFAULT_ACCOUNT", nil)
	k.Namespace = ns
	return k
}

func load(ctx context.Context, client *datastore.Client, ns string) ([]dsimport.PayeeIn, []dsimport.TxIn, error) {
	var payeeProps []datastore.PropertyList
	payeeKeys, err := client.GetAll(ctx, payeeQuery(ns), &payeeProps)
	if err != nil {
		return nil, nil, fmt.Errorf("read payees: %w", err)
	}
	payees := make([]dsimport.PayeeIn, len(payeeKeys))
	for i, k := range payeeKeys {
		m := firstProps(payeeProps[i])
		payees[i] = dsimport.PayeeIn{
			Name:        k.Name,
			Type:        asString(m["type"]),
			Description: asString(m["description"]),
		}
	}

	var txProps []datastore.PropertyList
	txKeys, err := client.GetAll(ctx, datastore.NewQuery("Transaction").Namespace(ns).Ancestor(accountKey(ns)), &txProps)
	if err != nil {
		return nil, nil, fmt.Errorf("read transactions: %w", err)
	}
	txs := make([]dsimport.TxIn, len(txKeys))
	for i, k := range txKeys {
		m := firstProps(txProps[i])
		in := dsimport.TxIn{ID: k.ID, Memo: asString(m["memo"]), PayeeProp: asString(m["payee"])}
		if k.Parent != nil {
			in.ParentName = k.Parent.Name
		}
		if when, ok := asTime(m["date"]); ok {
			in.Date = when
			in.HasDate = true
		}
		if amount, ok := asAmount(m["amount"]); ok {
			in.Amount = amount
			in.HasAmount = true
		}
		txs[i] = in
	}
	return payees, txs, nil
}

func firstProps(list datastore.PropertyList) map[string]interface{} {
	m := map[string]interface{}{}
	for _, p := range list {
		if _, ok := m[p.Name]; !ok {
			m[p.Name] = p.Value
		}
	}
	return m
}

func asString(v interface{}) string {
	s, _ := v.(string)
	return s
}

func asAmount(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	default:
		return 0, false
	}
}

func asTime(v interface{}) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		if t.IsZero() {
			return time.Time{}, false
		}
		return t, true
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z", "2006-01-02"} {
			if parsed, err := time.Parse(layout, t); err == nil {
				return parsed, true
			}
		}
	}
	return time.Time{}, false
}
