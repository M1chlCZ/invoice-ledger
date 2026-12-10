package invoiceledger

import (
	"fmt"
	"math"

	"github.com/google/uuid"
)

// The finding codes that Verify reports.
const (
	findingLineTotal       = "line-total"
	findingItemsTotal      = "items-total"
	findingDocumentTotal   = "document-total"
	findingSign            = "sign"
	findingCreditLink      = "credit-link"
	findingOverCredit      = "over-credit"
	findingDuplicateNumber = "duplicate-number"
	findingSnapshotDrift   = "snapshot-drift"
)

// VerifyFinding is one invariant violation that Verify found. Code names the
// invariant, Number is the number of the document the finding belongs to and
// Message explains the violation.
type VerifyFinding struct {
	Code    string `json:"code"`
	Number  string `json:"number"`
	Message string `json:"message"`
}

// VerifyReport is the result of one Verify run. Checked counts the documents
// that were read and Findings lists every violation in a stable order.
type VerifyReport struct {
	Checked  int             `json:"checked"`
	Findings []VerifyFinding `json:"findings"`
}

// OK reports whether Verify found no violation.
func (report VerifyReport) OK() bool {
	return len(report.Findings) == 0
}

// Verify checks documents against the ledger invariants and collects every
// violation instead of stopping at the first one. It reads the documents and
// never changes them.
//
// The findings, by code:
//
//   - line-total: a snapshot line breaks Quantity * UnitPriceMinor ==
//     TotalMinor, or carries a negative quantity, or a negative unit price on
//     a document that is not a credit note.
//   - items-total: the snapshot line totals do not add up to
//     Snapshot.ItemsMinor + Snapshot.ShippingMinor. The snapshot carries the
//     shipping line, so the frozen lines include shipping.
//   - document-total: ItemsMinor + ShippingMinor - DiscountMinor !=
//     TotalMinor, or the arithmetic overflows.
//   - sign: an invoice total is negative, or a credit-note total is positive.
//   - credit-link: a credit note has no original invoice, links a document
//     that is missing or is not an invoice, names another original number, or
//     does not negate a positive amount.
//   - over-credit: the linked credit notes exceed the original invoice total.
//     An invoice with a negative total is reported as a sign finding instead.
//   - duplicate-number: two documents share one number.
//   - snapshot-drift: a top-level document field differs from its frozen
//     snapshot value.
//
// A document of an unknown kind is still checked for line arithmetic, totals,
// drift and duplicate numbers; the sign and credit rules apply to invoices
// and credit notes only.
func Verify(documents []Document) VerifyReport {
	report := VerifyReport{Checked: len(documents)}
	byID := indexByID(documents)
	numbers := make(map[string]int, len(documents))
	for _, document := range documents {
		verifyLines(&report, document)
		verifyTotals(&report, document)
		verifySign(&report, document)
		verifySnapshot(&report, document)
		verifyCreditLink(&report, document, byID)
		verifyNumber(&report, document, numbers)
	}
	verifyOverCredit(&report, documents)
	return report
}

func indexByID(documents []Document) map[uuid.UUID]Document {
	byID := make(map[uuid.UUID]Document, len(documents))
	for _, document := range documents {
		if _, exists := byID[document.ID]; !exists {
			byID[document.ID] = document
		}
	}
	return byID
}

func (report *VerifyReport) add(code, number, message string) {
	report.Findings = append(report.Findings, VerifyFinding{
		Code: code, Number: number, Message: message,
	})
}

func verifyLines(report *VerifyReport, document Document) {
	var sum int64
	overflowed := false
	for position, line := range document.Snapshot.Lines {
		if message := lineMessage(document.Kind, line, position+1); message != "" {
			report.add(findingLineTotal, document.Number, message)
		}
		next, ok := addInt64(sum, line.TotalMinor)
		if !ok {
			overflowed = true
			continue
		}
		sum = next
	}
	if overflowed {
		report.add(
			findingItemsTotal, document.Number,
			"the snapshot line totals overflow int64",
		)
		return
	}
	expected, ok := addInt64(document.Snapshot.ItemsMinor, document.Snapshot.ShippingMinor)
	if !ok {
		report.add(
			findingItemsTotal, document.Number,
			"the snapshot items and shipping totals overflow int64",
		)
		return
	}
	if sum != expected {
		report.add(findingItemsTotal, document.Number, fmt.Sprintf(
			"snapshot line totals %d do not add up to items %d plus shipping %d",
			sum, document.Snapshot.ItemsMinor, document.Snapshot.ShippingMinor,
		))
	}
}

func lineMessage(kind Kind, line Line, position int) string {
	if line.Quantity < 0 {
		return fmt.Sprintf("line %d has a negative quantity %d", position, line.Quantity)
	}
	if kind != KindCreditNote && line.UnitPriceMinor < 0 {
		return fmt.Sprintf("line %d has a negative unit price %d", position, line.UnitPriceMinor)
	}
	product, ok := multiplyInt64(line.UnitPriceMinor, line.Quantity)
	if !ok {
		return fmt.Sprintf(
			"line %d quantity %d times unit price %d overflows int64",
			position, line.Quantity, line.UnitPriceMinor,
		)
	}
	if product != line.TotalMinor {
		return fmt.Sprintf(
			"line %d quantity %d times unit price %d is %d, want total %d",
			position, line.Quantity, line.UnitPriceMinor, product, line.TotalMinor,
		)
	}
	return ""
}

func verifyTotals(report *VerifyReport, document Document) {
	sum, ok := addInt64(document.ItemsMinor, document.ShippingMinor)
	if ok {
		sum, ok = subtractInt64(sum, document.DiscountMinor)
	}
	if !ok {
		report.add(
			findingDocumentTotal, document.Number,
			"items, shipping and discount overflow int64",
		)
		return
	}
	if sum != document.TotalMinor {
		report.add(findingDocumentTotal, document.Number, fmt.Sprintf(
			"items %d plus shipping %d minus discount %d is %d, want total %d",
			document.ItemsMinor, document.ShippingMinor, document.DiscountMinor,
			sum, document.TotalMinor,
		))
	}
}

func verifySign(report *VerifyReport, document Document) {
	switch document.Kind {
	case KindInvoice:
		if document.TotalMinor < 0 {
			report.add(findingSign, document.Number, fmt.Sprintf(
				"invoice total %d must be zero or positive", document.TotalMinor,
			))
		}
	case KindCreditNote:
		if document.TotalMinor > 0 {
			report.add(findingSign, document.Number, fmt.Sprintf(
				"credit-note total %d must be zero or negative", document.TotalMinor,
			))
		}
	}
}

func verifySnapshot(report *VerifyReport, document Document) {
	snapshot := document.Snapshot
	texts := []struct {
		field  string
		top    string
		frozen string
	}{
		{"number", document.Number, snapshot.Number},
		{"kind", string(document.Kind), string(snapshot.Kind)},
		{"original number", document.OriginalNumber, snapshot.OriginalNumber},
		{"order number", document.OrderNumber, snapshot.OrderNumber},
		{"currency", document.Currency, snapshot.Currency},
		{"supply date", document.SupplyDate, snapshot.SupplyDate},
		{"issued date", document.IssuedDate, snapshot.IssuedDate},
		{"reason", document.Reason, snapshot.Reason},
		{"locale", document.Locale, snapshot.Locale},
	}
	for _, text := range texts {
		if text.top != text.frozen {
			report.add(findingSnapshotDrift, document.Number, fmt.Sprintf(
				"%s %q differs from the snapshot value %q",
				text.field, text.top, text.frozen,
			))
		}
	}
	amounts := []struct {
		field  string
		top    int64
		frozen int64
	}{
		{"items total", document.ItemsMinor, snapshot.ItemsMinor},
		{"shipping total", document.ShippingMinor, snapshot.ShippingMinor},
		{"discount total", document.DiscountMinor, snapshot.DiscountMinor},
		{"total", document.TotalMinor, snapshot.TotalMinor},
	}
	for _, amount := range amounts {
		if amount.top != amount.frozen {
			report.add(findingSnapshotDrift, document.Number, fmt.Sprintf(
				"%s %d differs from the snapshot value %d",
				amount.field, amount.top, amount.frozen,
			))
		}
	}
	if document.Paid != snapshot.Paid {
		report.add(findingSnapshotDrift, document.Number, fmt.Sprintf(
			"paid %t differs from the snapshot value %t",
			document.Paid, snapshot.Paid,
		))
	}
}

func verifyCreditLink(report *VerifyReport, document Document, byID map[uuid.UUID]Document) {
	if document.Kind != KindCreditNote {
		return
	}
	if document.OriginalID == nil {
		report.add(findingCreditLink, document.Number, "credit note has no original invoice")
		return
	}
	original, exists := byID[*document.OriginalID]
	if !exists {
		report.add(findingCreditLink, document.Number, fmt.Sprintf(
			"original invoice %s is not in the ledger", *document.OriginalID,
		))
		return
	}
	if original.Kind != KindInvoice {
		report.add(findingCreditLink, document.Number, fmt.Sprintf(
			"original document %s is not an invoice", original.Number,
		))
	}
	if document.OriginalNumber != original.Number {
		report.add(findingCreditLink, document.Number, fmt.Sprintf(
			"original number %q does not match the linked invoice %q",
			document.OriginalNumber, original.Number,
		))
	}
	if document.TotalMinor >= 0 {
		report.add(findingCreditLink, document.Number, fmt.Sprintf(
			"credit-note total %d does not negate a positive amount",
			document.TotalMinor,
		))
	}
}

func verifyNumber(report *VerifyReport, document Document, numbers map[string]int) {
	if document.Number == "" {
		return
	}
	numbers[document.Number]++
	if numbers[document.Number] > 1 {
		report.add(findingDuplicateNumber, document.Number, fmt.Sprintf(
			"number %q is used by %d documents",
			document.Number, numbers[document.Number],
		))
	}
}

func verifyOverCredit(report *VerifyReport, documents []Document) {
	credited := make(map[uuid.UUID]int64)
	overflowed := make(map[uuid.UUID]bool)
	for _, document := range documents {
		if document.Kind != KindCreditNote || document.OriginalID == nil {
			continue
		}
		next, ok := addInt64(credited[*document.OriginalID], document.TotalMinor)
		if !ok {
			overflowed[*document.OriginalID] = true
			continue
		}
		credited[*document.OriginalID] = next
	}
	checked := make(map[uuid.UUID]bool)
	for _, document := range documents {
		if document.Kind != KindInvoice || checked[document.ID] {
			continue
		}
		checked[document.ID] = true
		linked := credited[document.ID]
		if overflowed[document.ID] {
			report.add(findingOverCredit, document.Number,
				"the linked credit-note totals overflow int64")
			continue
		}
		if linked >= 0 || document.TotalMinor < 0 {
			continue
		}
		remaining, ok := addInt64(document.TotalMinor, linked)
		if !ok {
			report.add(findingOverCredit, document.Number,
				"the invoice total and the linked credit notes overflow int64")
			continue
		}
		if remaining < 0 {
			report.add(findingOverCredit, document.Number, fmt.Sprintf(
				"linked credit notes total %d exceed the invoice total %d",
				linked, document.TotalMinor,
			))
		}
	}
}

func multiplyInt64(first, second int64) (int64, bool) {
	if first == 0 || second == 0 {
		return 0, true
	}
	if (first == math.MinInt64 && second == -1) ||
		(second == math.MinInt64 && first == -1) {
		return 0, false
	}
	product := first * second
	if product/second != first {
		return 0, false
	}
	return product, true
}

func subtractInt64(current, delta int64) (int64, bool) {
	if delta > 0 && current < math.MinInt64+delta {
		return 0, false
	}
	if delta < 0 && current > math.MaxInt64+delta {
		return 0, false
	}
	return current - delta, true
}
