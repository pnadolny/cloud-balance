// Command prune-payees lists payees that have no transactions.
// Pass -delete to remove them.
package main

import (
	"flag"
	"fmt"
	"log"

	"cloud-balance/internal/store"
)

func main() {
	dbPath := flag.String("db", "data/cloudbalance.db", "SQLite database file")
	doDelete := flag.Bool("delete", false, "delete payees that have no transactions")
	flag.Parse()

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	var names []string
	if *doDelete {
		names, err = st.DeleteUnusedPayees()
	} else {
		names, err = st.UnusedPayees()
	}
	if err != nil {
		log.Fatal(err)
	}
	if len(names) == 0 {
		fmt.Println("No payees without transactions.")
		return
	}
	for _, name := range names {
		fmt.Println(name)
	}
	if *doDelete {
		fmt.Printf("Deleted %d payees.\n", len(names))
		return
	}
	fmt.Printf("%d payees have no transactions. Re-run with -delete to remove them.\n", len(names))
}
