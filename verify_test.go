package invoiceledger_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/m1chlcz/invoice-ledger"
)

var (
	verifyInvoiceID = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	verifyOrderID   = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	verifyCreditID  = uuid.MustParse("33333333-3333-3333-3333-333333333333")
	verifyOtherID   = uuid.MustParse("44444444-4444-4444-4444-444444444444")
)

// verifyInvoice returns a consistent invoice: two lines that add up to the
// items and shipping totals, a reconciled total and a snapshot that matches
// every top-level field.
func verifyInvoice() invoiceledger.Document {
	orderID := verifyOrderID
	snapshot := invoiceledger.Snapshot{
		Number:      "FA-2026-000001",
		Kind:        invoiceledger.KindInvoice,
		IssuedDate:  "2026-03-15",
		SupplyDate:  "2026-03-14",
		OrderNumber: "1001",
		Locale:      "cs-CZ",
		Currency:    "CZK",
		Seller: invoiceledger.Party{
			Name: "Example Seller", Address: "1 Example Street",
			Email: "seller@example.com",
		},
		Buyer: invoiceledger.Party{
			Name: "Example Buyer", Address: "1 Example Street",
			Email: "buyer@example.com",
		},
		Lines: []invoiceledger.Line{
			{Name: "Example product", Quantity: 2, UnitPriceMinor: 500, TotalMinor: 1000},
			{Name: "Shipping", Quantity: 1, UnitPriceMinor: 100, TotalMinor: 100},
		},
		ItemsMinor:    1000,
		ShippingMinor: 100,
		DiscountMinor: 0,
		TotalMinor:    1100,
		Paid:          true,
	}
	return invoiceledger.Document{
		ID:             verifyInvoiceID,
		SequenceYear:   2026,
		SequenceNumber: 1,
		Number:         snapshot.Number,
		Kind:           snapshot.Kind,
		OrderID:        &orderID,
		OrderNumber:    snapshot.OrderNumber,
		Currency:       snapshot.Currency,
		ItemsMinor:     snapshot.ItemsMinor,
		ShippingMinor:  snapshot.ShippingMinor,
		DiscountMinor:  snapshot.DiscountMinor,
		TotalMinor:     snapshot.TotalMinor,
		SupplyDate:     snapshot.SupplyDate,
		IssuedDate:     snapshot.IssuedDate,
		Paid:           snapshot.Paid,
		Locale:         snapshot.Locale,
		BuyerCountry:   "CZ",
		Snapshot:       snapshot,
	}
}

// verifyCreditNote returns a consistent credit note linked to original.
func verifyCreditNote(
	id uuid.UUID,
	number string,
	amountMinor int64,
	original invoiceledger.Document,
) invoiceledger.Document {
	originalID := original.ID
	snapshot := invoiceledger.Snapshot{
		Number:         number,
		Kind:           invoiceledger.KindCreditNote,
		OriginalNumber: original.Number,
		IssuedDate:     "2026-03-16",
		SupplyDate:     "2026-03-16",
		OrderNumber:    original.Snapshot.OrderNumber,
		Locale:         original.Locale,
		Currency:       original.Currency,
		Seller:         original.Snapshot.Seller,
		Buyer:          original.Snapshot.Buyer,
		Lines: []invoiceledger.Line{{
			Name:           "Credit note for " + original.Number,
			Configuration:  "partial refund",
			Quantity:       1,
			UnitPriceMinor: -amountMinor,
			TotalMinor:     -amountMinor,
		}},
		ItemsMinor:    -amountMinor,
		ShippingMinor: 0,
		DiscountMinor: 0,
		TotalMinor:    -amountMinor,
		Reason:        "partial refund",
		Paid:          original.Paid,
	}
	return invoiceledger.Document{
		ID:              id,
		SequenceYear:    2026,
		SequenceNumber:  2,
		Number:          snapshot.Number,
		Kind:            snapshot.Kind,
		OrderNumber:     snapshot.OrderNumber,
		OriginalID:      &originalID,
		OriginalNumber:  original.Number,
		RefundReference: "REF-100",
		RefundedOn:      "2026-03-16",
		Currency:        snapshot.Currency,
		ItemsMinor:      snapshot.ItemsMinor,
		ShippingMinor:   snapshot.ShippingMinor,
		DiscountMinor:   snapshot.DiscountMinor,
		TotalMinor:      snapshot.TotalMinor,
		SupplyDate:      snapshot.SupplyDate,
		IssuedDate:      snapshot.IssuedDate,
		Paid:            snapshot.Paid,
		Reason:          snapshot.Reason,
		Locale:          snapshot.Locale,
		BuyerCountry:    "CZ",
		Snapshot:        snapshot,
	}
}

func hasVerifyFinding(report invoiceledger.VerifyReport, code string) bool {
	for _, finding := range report.Findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func verifyCodes(report invoiceledger.VerifyReport) []string {
	codes := make([]string, 0, len(report.Findings))
	for _, finding := range report.Findings {
		codes = append(codes, finding.Code)
	}
	return codes
}

func TestVerifyCleanLedger(t *testing.T) {
	t.Parallel()

	invoice := verifyInvoice()
	credit := verifyCreditNote(verifyCreditID, "OP-2026-000002", 400, invoice)
	report := invoiceledger.Verify([]invoiceledger.Document{invoice, credit})
	if !report.OK() || len(report.Findings) != 0 {
		t.Fatalf("report = %+v", report)
	}
	if report.Checked != 2 {
		t.Fatalf("checked = %d, want 2", report.Checked)
	}
}

func TestVerifyEmptyLedger(t *testing.T) {
	t.Parallel()

	report := invoiceledger.Verify(nil)
	if !report.OK() || report.Checked != 0 || len(report.Findings) != 0 {
		t.Fatalf("report = %+v", report)
	}
}

func TestVerifyReportsLineTotal(t *testing.T) {
	t.Parallel()

	invoice := verifyInvoice()
	invoice.Snapshot.Lines[0].TotalMinor = 900
	report := invoiceledger.Verify([]invoiceledger.Document{invoice})
	if report.OK() {
		t.Fatalf("clean report for a broken line: %+v", report)
	}
	if !hasVerifyFinding(report, "line-total") {
		t.Fatalf("codes = %v", verifyCodes(report))
	}
}

func TestVerifyReportsItemsTotal(t *testing.T) {
	t.Parallel()

	invoice := verifyInvoice()
	invoice.Snapshot.ItemsMinor = 1200
	invoice.ItemsMinor = 1200
	report := invoiceledger.Verify([]invoiceledger.Document{invoice})
	if report.OK() {
		t.Fatalf("clean report for a broken line sum: %+v", report)
	}
	if !hasVerifyFinding(report, "items-total") {
		t.Fatalf("codes = %v", verifyCodes(report))
	}
}

func TestVerifyReportsDocumentTotal(t *testing.T) {
	t.Parallel()

	invoice := verifyInvoice()
	invoice.TotalMinor = 1200
	invoice.Snapshot.TotalMinor = 1200
	report := invoiceledger.Verify([]invoiceledger.Document{invoice})
	if report.OK() {
		t.Fatalf("clean report for a broken total: %+v", report)
	}
	if !hasVerifyFinding(report, "document-total") {
		t.Fatalf("codes = %v", verifyCodes(report))
	}
}

func TestVerifyReportsSign(t *testing.T) {
	t.Parallel()

	t.Run("negative invoice total", func(t *testing.T) {
		t.Parallel()

		invoice := verifyInvoice()
		invoice.TotalMinor = -1100
		invoice.Snapshot.TotalMinor = -1100
		invoice.ItemsMinor = -1100
		invoice.Snapshot.ItemsMinor = -1100
		invoice.ShippingMinor = 0
		invoice.Snapshot.ShippingMinor = 0
		invoice.Snapshot.Lines = []invoiceledger.Line{
			{Name: "Example product", Quantity: 2, UnitPriceMinor: -550, TotalMinor: -1100},
		}
		report := invoiceledger.Verify([]invoiceledger.Document{invoice})
		if !hasVerifyFinding(report, "sign") {
			t.Fatalf("codes = %v", verifyCodes(report))
		}
	})

	t.Run("positive credit-note total", func(t *testing.T) {
		t.Parallel()

		invoice := verifyInvoice()
		credit := verifyCreditNote(verifyCreditID, "OP-2026-000002", 400, invoice)
		credit.TotalMinor = 400
		credit.Snapshot.TotalMinor = 400
		credit.ItemsMinor = 400
		credit.Snapshot.ItemsMinor = 400
		credit.Snapshot.Lines[0].UnitPriceMinor = 400
		credit.Snapshot.Lines[0].TotalMinor = 400
		report := invoiceledger.Verify([]invoiceledger.Document{invoice, credit})
		if !hasVerifyFinding(report, "sign") {
			t.Fatalf("codes = %v", verifyCodes(report))
		}
	})
}

func TestVerifyReportsCreditLink(t *testing.T) {
	t.Parallel()

	invoice := verifyInvoice()

	t.Run("missing original id", func(t *testing.T) {
		t.Parallel()

		credit := verifyCreditNote(verifyCreditID, "OP-2026-000002", 400, invoice)
		credit.OriginalID = nil
		report := invoiceledger.Verify([]invoiceledger.Document{invoice, credit})
		if !hasVerifyFinding(report, "credit-link") {
			t.Fatalf("codes = %v", verifyCodes(report))
		}
	})

	t.Run("unknown original", func(t *testing.T) {
		t.Parallel()

		credit := verifyCreditNote(verifyCreditID, "OP-2026-000002", 400, invoice)
		unknown := verifyOtherID
		credit.OriginalID = &unknown
		report := invoiceledger.Verify([]invoiceledger.Document{invoice, credit})
		if !hasVerifyFinding(report, "credit-link") {
			t.Fatalf("codes = %v", verifyCodes(report))
		}
	})

	t.Run("original is not an invoice", func(t *testing.T) {
		t.Parallel()

		credit := verifyCreditNote(verifyCreditID, "OP-2026-000002", 400, invoice)
		second := verifyCreditNote(verifyOtherID, "OP-2026-000003", 100, invoice)
		originalID := credit.ID
		second.OriginalID = &originalID
		report := invoiceledger.Verify([]invoiceledger.Document{invoice, credit, second})
		if !hasVerifyFinding(report, "credit-link") {
			t.Fatalf("codes = %v", verifyCodes(report))
		}
	})

	t.Run("zero amount", func(t *testing.T) {
		t.Parallel()

		credit := verifyCreditNote(verifyCreditID, "OP-2026-000002", 0, invoice)
		report := invoiceledger.Verify([]invoiceledger.Document{invoice, credit})
		if !hasVerifyFinding(report, "credit-link") {
			t.Fatalf("codes = %v", verifyCodes(report))
		}
	})

	t.Run("original number mismatch", func(t *testing.T) {
		t.Parallel()

		credit := verifyCreditNote(verifyCreditID, "OP-2026-000002", 400, invoice)
		credit.OriginalNumber = "FA-2026-000099"
		credit.Snapshot.OriginalNumber = "FA-2026-000099"
		report := invoiceledger.Verify([]invoiceledger.Document{invoice, credit})
		if !hasVerifyFinding(report, "credit-link") {
			t.Fatalf("codes = %v", verifyCodes(report))
		}
	})
}

func TestVerifyReportsOverCredit(t *testing.T) {
	t.Parallel()

	invoice := verifyInvoice()
	first := verifyCreditNote(verifyCreditID, "OP-2026-000002", 800, invoice)
	second := verifyCreditNote(verifyOtherID, "OP-2026-000003", 800, invoice)
	report := invoiceledger.Verify([]invoiceledger.Document{invoice, first, second})
	if report.OK() {
		t.Fatalf("clean report for an over-credited invoice: %+v", report)
	}
	if !hasVerifyFinding(report, "over-credit") {
		t.Fatalf("codes = %v", verifyCodes(report))
	}
}

func TestVerifyDoesNotReportAnUncreditedInvoiceAsOverCredited(t *testing.T) {
	t.Parallel()

	invoice := verifyInvoice()
	invoice.ItemsMinor = -1100
	invoice.Snapshot.ItemsMinor = -1100
	invoice.ShippingMinor = 0
	invoice.Snapshot.ShippingMinor = 0
	invoice.TotalMinor = -1100
	invoice.Snapshot.TotalMinor = -1100
	invoice.Snapshot.Lines = []invoiceledger.Line{
		{Name: "Example product", Quantity: 2, UnitPriceMinor: -550, TotalMinor: -1100},
	}
	report := invoiceledger.Verify([]invoiceledger.Document{invoice})
	if !hasVerifyFinding(report, "sign") {
		t.Fatalf("codes = %v", verifyCodes(report))
	}
	if hasVerifyFinding(report, "over-credit") {
		t.Fatalf("uncredited invoice reported as over-credited: %+v", report.Findings)
	}
}

func TestVerifyReportsDuplicateNumber(t *testing.T) {
	t.Parallel()

	invoice := verifyInvoice()
	duplicate := verifyInvoice()
	duplicate.ID = verifyOtherID
	duplicate.OrderID = nil
	report := invoiceledger.Verify([]invoiceledger.Document{invoice, duplicate})
	if report.OK() {
		t.Fatalf("clean report for a duplicate number: %+v", report)
	}
	if !hasVerifyFinding(report, "duplicate-number") {
		t.Fatalf("codes = %v", verifyCodes(report))
	}
}

func TestVerifyReportsSnapshotDrift(t *testing.T) {
	t.Parallel()

	invoice := verifyInvoice()
	invoice.Currency = "EUR"
	report := invoiceledger.Verify([]invoiceledger.Document{invoice})
	if report.OK() {
		t.Fatalf("clean report for a drifted document: %+v", report)
	}
	if !hasVerifyFinding(report, "snapshot-drift") {
		t.Fatalf("codes = %v", verifyCodes(report))
	}
	if len(report.Findings) != 1 {
		t.Fatalf("findings = %+v, want exactly one", report.Findings)
	}
	if report.Findings[0].Number != invoice.Number {
		t.Fatalf("finding number = %q, want %q", report.Findings[0].Number, invoice.Number)
	}
}

// brokenDocuments returns one ledger that violates every invariant class.
func brokenDocuments() []invoiceledger.Document {
	lineBroken := verifyInvoice()
	lineBroken.Snapshot.Lines[0].TotalMinor = 900

	totalBroken := verifyInvoice()
	totalBroken.ID = uuid.MustParse("55555555-5555-5555-5555-555555555555")
	totalBroken.Number = "FA-2026-000004"
	totalBroken.Snapshot.Number = totalBroken.Number
	totalBroken.TotalMinor = 1200
	totalBroken.Snapshot.TotalMinor = 1200

	negative := verifyInvoice()
	negative.ID = uuid.MustParse("66666666-6666-6666-6666-666666666666")
	negative.Number = "FA-2026-000005"
	negative.Snapshot.Number = negative.Number
	negative.ItemsMinor = -1100
	negative.Snapshot.ItemsMinor = -1100
	negative.ShippingMinor = 0
	negative.Snapshot.ShippingMinor = 0
	negative.TotalMinor = -1100
	negative.Snapshot.TotalMinor = -1100
	negative.Snapshot.Lines = []invoiceledger.Line{
		{Name: "Example product", Quantity: 2, UnitPriceMinor: -550, TotalMinor: -1100},
	}

	drifted := verifyInvoice()
	drifted.ID = uuid.MustParse("77777777-7777-7777-7777-777777777777")
	drifted.Number = "FA-2026-000006"
	drifted.Snapshot.Number = drifted.Number
	drifted.Locale = "en"

	original := verifyInvoice()
	original.ID = uuid.MustParse("88888888-8888-8888-8888-888888888888")
	original.Number = "FA-2026-000007"
	original.Snapshot.Number = original.Number
	orphan := verifyCreditNote(
		uuid.MustParse("99999999-9999-9999-9999-999999999999"),
		"OP-2026-000008", 100, original,
	)
	missing := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	orphan.OriginalID = &missing

	overCredited := verifyInvoice()
	overCredited.ID = uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")
	overCredited.Number = "FA-2026-000009"
	overCredited.Snapshot.Number = overCredited.Number
	first := verifyCreditNote(
		uuid.MustParse("cccccccc-cccc-cccc-cccc-cccccccccccc"),
		"OP-2026-000010", 800, overCredited,
	)
	second := verifyCreditNote(
		uuid.MustParse("dddddddd-dddd-dddd-dddd-dddddddddddd"),
		"OP-2026-000011", 800, overCredited,
	)

	duplicateA := verifyInvoice()
	duplicateA.ID = uuid.MustParse("eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee")
	duplicateA.Number = "FA-2026-000012"
	duplicateA.Snapshot.Number = duplicateA.Number
	duplicateB := verifyInvoice()
	duplicateB.ID = uuid.MustParse("ffffffff-ffff-ffff-ffff-ffffffffffff")
	duplicateB.Number = "FA-2026-000012"
	duplicateB.Snapshot.Number = duplicateB.Number

	return []invoiceledger.Document{
		lineBroken, totalBroken, negative, drifted,
		original, orphan, overCredited, first, second,
		duplicateA, duplicateB,
	}
}

func TestVerifyReportsEveryInvariantClass(t *testing.T) {
	t.Parallel()

	documents := brokenDocuments()
	report := invoiceledger.Verify(documents)
	if report.OK() {
		t.Fatal("clean report for a broken ledger")
	}
	if report.Checked != len(documents) {
		t.Fatalf("checked = %d, want %d", report.Checked, len(documents))
	}
	codes := []string{
		"line-total", "items-total", "document-total", "sign",
		"credit-link", "over-credit", "duplicate-number", "snapshot-drift",
	}
	for _, code := range codes {
		if !hasVerifyFinding(report, code) {
			t.Errorf("missing %s: %v", code, verifyCodes(report))
		}
	}
	for _, finding := range report.Findings {
		if finding.Number == "" || finding.Message == "" {
			t.Errorf("incomplete finding: %+v", finding)
		}
	}
}

func TestVerifyKeepsCheckingAfterTheFirstFinding(t *testing.T) {
	t.Parallel()

	first := verifyInvoice()
	first.Snapshot.Lines[0].TotalMinor = 900
	second := verifyInvoice()
	second.ID = verifyOtherID
	second.Number = "FA-2026-000002"
	second.Snapshot.Number = second.Number
	second.Currency = "EUR"
	report := invoiceledger.Verify([]invoiceledger.Document{first, second})
	if !hasVerifyFinding(report, "line-total") || !hasVerifyFinding(report, "snapshot-drift") {
		t.Fatalf("codes = %v, want findings from both documents", verifyCodes(report))
	}
	numbers := make(map[string]bool)
	for _, finding := range report.Findings {
		numbers[finding.Number] = true
	}
	if !numbers[first.Number] || !numbers[second.Number] {
		t.Fatalf("findings cover %v, want both documents", numbers)
	}
}

func TestVerifyDoesNotChangeTheInput(t *testing.T) {
	t.Parallel()

	documents := brokenDocuments()
	before := len(documents[0].Snapshot.Lines)
	invoiceledger.Verify(documents)
	if len(documents[0].Snapshot.Lines) != before {
		t.Fatalf("lines = %+v", documents[0].Snapshot.Lines)
	}
}
