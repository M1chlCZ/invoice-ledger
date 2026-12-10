// Command ledgerctl exports and verifies the invoice ledger.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/m1chlcz/invoice-ledger"
	"github.com/m1chlcz/invoice-ledger/postgres"
)

const usageText = `usage: ledgerctl <command> [flags]

commands:
  export-csv  write ledger documents as CSV
  verify      check ledger documents against the ledger invariants

flags:
  -database-url  PostgreSQL connection string (default INVOICELEDGER_DATABASE_URL)
  -input         JSON file with an array of documents (offline source)
  -output        output file (default stdout, export-csv only)
  -json          print the verification report as JSON (verify only)

exit codes:
  0  success
  1  runtime failure, or verification findings
  2  usage error
`

type documentFetcher func(ctx context.Context, databaseURL string) ([]invoiceledger.Document, error)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return runWith(args, stdout, stderr, fetchDocuments)
}

// runWith is the testable CLI logic. fetch supplies the database export so
// tests can replace it without a running PostgreSQL server.
func runWith(args []string, stdout, stderr io.Writer, fetch documentFetcher) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	switch args[0] {
	case "export-csv":
		return runExportCSV(args[1:], stdout, stderr, fetch)
	case "verify":
		return runVerify(args[1:], stdout, stderr, fetch)
	default:
		fmt.Fprintf(stderr, "ledgerctl: unknown command %q\n", args[0])
		fmt.Fprint(stderr, usageText)
		return 2
	}
}

func runExportCSV(args []string, stdout, stderr io.Writer, fetch documentFetcher) int {
	flags := flag.NewFlagSet("ledgerctl export-csv", flag.ContinueOnError)
	flags.SetOutput(stderr)
	databaseURL := flags.String(
		"database-url", os.Getenv("INVOICELEDGER_DATABASE_URL"),
		"PostgreSQL connection string",
	)
	input := flags.String("input", "", "JSON file with an array of documents")
	output := flags.String("output", "", "output file (default stdout)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "ledgerctl: unexpected arguments")
		return 2
	}
	if err := validateSource(flags, *databaseURL, *input); err != nil {
		fmt.Fprintf(stderr, "ledgerctl: %v\n", err)
		return 2
	}
	ctx := context.Background()
	documents, err := loadDocuments(ctx, *databaseURL, *input, fetch)
	if err != nil {
		fmt.Fprintf(stderr, "ledgerctl: %v\n", err)
		return 1
	}
	writer, closeWriter, err := openOutput(*output, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "ledgerctl: %v\n", err)
		return 1
	}
	if exportErr := invoiceledger.ExportCSV(writer, documents); exportErr != nil {
		_ = closeWriter()
		fmt.Fprintf(stderr, "ledgerctl: %v\n", exportErr)
		return 1
	}
	if closeErr := closeWriter(); closeErr != nil {
		fmt.Fprintf(stderr, "ledgerctl: %v\n", closeErr)
		return 1
	}
	return 0
}

func runVerify(args []string, stdout, stderr io.Writer, fetch documentFetcher) int {
	flags := flag.NewFlagSet("ledgerctl verify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	databaseURL := flags.String(
		"database-url", os.Getenv("INVOICELEDGER_DATABASE_URL"),
		"PostgreSQL connection string",
	)
	input := flags.String("input", "", "JSON file with an array of documents")
	asJSON := flags.Bool("json", false, "print the report as JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "ledgerctl: unexpected arguments")
		return 2
	}
	if err := validateSource(flags, *databaseURL, *input); err != nil {
		fmt.Fprintf(stderr, "ledgerctl: %v\n", err)
		return 2
	}
	documents, err := loadDocuments(context.Background(), *databaseURL, *input, fetch)
	if err != nil {
		fmt.Fprintf(stderr, "ledgerctl: %v\n", err)
		return 1
	}
	report := invoiceledger.Verify(documents)
	if writeErr := writeVerifyReport(stdout, report, *asJSON); writeErr != nil {
		fmt.Fprintf(stderr, "ledgerctl: %v\n", writeErr)
		return 1
	}
	if !report.OK() {
		return 1
	}
	return 0
}

func validateSource(flags *flag.FlagSet, databaseURL, input string) error {
	databaseProvided := false
	flags.Visit(func(visited *flag.Flag) {
		if visited.Name == "database-url" {
			databaseProvided = true
		}
	})
	if input != "" && databaseProvided {
		return errors.New("-database-url and -input are mutually exclusive")
	}
	if input == "" && databaseURL == "" {
		return errors.New("-database-url, INVOICELEDGER_DATABASE_URL or -input is required")
	}
	return nil
}

type verifyOutput struct {
	Checked  int                           `json:"checked"`
	OK       bool                          `json:"ok"`
	Findings []invoiceledger.VerifyFinding `json:"findings"`
}

func writeVerifyReport(
	writer io.Writer,
	report invoiceledger.VerifyReport,
	asJSON bool,
) error {
	if asJSON {
		findings := report.Findings
		if findings == nil {
			findings = []invoiceledger.VerifyFinding{}
		}
		encoder := json.NewEncoder(writer)
		encoder.SetIndent("", "  ")
		return encoder.Encode(verifyOutput{
			Checked: report.Checked, OK: report.OK(), Findings: findings,
		})
	}
	noun := "documents"
	if report.Checked == 1 {
		noun = "document"
	}
	fmt.Fprintf(writer, "checked %d %s\n", report.Checked, noun)
	for _, finding := range report.Findings {
		fmt.Fprintf(writer, "%s [%s] %s\n", finding.Number, finding.Code, finding.Message)
	}
	if report.OK() {
		fmt.Fprintln(writer, "no findings")
		return nil
	}
	fmt.Fprintf(writer, "%d findings\n", len(report.Findings))
	return nil
}

func loadDocuments(
	ctx context.Context,
	databaseURL, input string,
	fetch documentFetcher,
) ([]invoiceledger.Document, error) {
	if input != "" {
		return readDocumentsFile(input)
	}
	return fetch(ctx, databaseURL)
}

func readDocumentsFile(path string) ([]invoiceledger.Document, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open input %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	decoder := json.NewDecoder(file)
	var documents []invoiceledger.Document
	if err := decoder.Decode(&documents); err != nil {
		return nil, fmt.Errorf("decode input %s: %w", path, err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("decode input %s: unexpected trailing content", path)
	}
	return documents, nil
}

func openOutput(path string, stdout io.Writer) (io.Writer, func() error, error) {
	if path == "" || path == "-" {
		return stdout, func() error { return nil }, nil
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open output %s: %w", path, err)
	}
	return file, file.Close, nil
}

func fetchDocuments(ctx context.Context, databaseURL string) ([]invoiceledger.Document, error) {
	store, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	return store.ListDocuments(ctx)
}
