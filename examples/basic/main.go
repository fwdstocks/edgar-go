package main

import (
	"context"
	"fmt"
	"log"
	"time"

	edgar "github.com/fwdstocks/edgar-go"
)

func main() {
	// Replace with your own app name and contact email per SEC Fair-Access policy.
	client := edgar.New("FwdStocksExample dev@fwdstocks.com")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. Fetch latest 3 10-K filings for Apple (CIK 320193)
	co, err := client.Company(ctx, 320193)
	if err != nil {
		log.Fatal(err)
	}
	filings, err := co.LatestFilings(ctx, "10-K", 3)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Latest 10-K filings:")
	for _, f := range filings {
		fmt.Printf("  %s  filed %s  accession=%s\n", f.Form, f.FilingDate.Format("2006-01-02"), f.AccessionNo)
	}

	// 2. Fetch CompanyFacts and print recent annual NetIncomeLoss
	facts, err := client.CompanyFacts(ctx, 320193)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("\nCompanyFacts for %s (CIK %d): %d total facts\n", facts.EntityName, facts.CIK, len(facts.Facts))
	shown := 0
	for _, f := range facts.Facts {
		if f.Taxonomy == "us-gaap" && f.Concept == "NetIncomeLoss" && f.Form == "10-K" && f.Unit == "USD" {
			fmt.Printf("  FY%d (%s -> %s): $%s\n", f.FiscalYear, f.Start.Format("2006-01-02"), f.End.Format("2006-01-02"), f.Value)
			shown++
			if shown >= 3 {
				break
			}
		}
	}
}
