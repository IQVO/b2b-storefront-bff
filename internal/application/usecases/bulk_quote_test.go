package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

const (
	bulkBody     = `{"postalPrefix":"787","items":[{"catalogItemId":"p1","quantity":120},{"catalogItemId":"p2","quantity":30}]}`
	chargesReply = `{"tiers":[{"tier":"STANDARD","charge":{"amount":"0.00","currency":"USD"}},{"tier":"NEXT_DAY","charge":{"amount":"12.99","currency":"USD"},"freeOver":{"amount":"99.00","currency":"USD"}}]}`
)

func TestBulkQuoteComposesEstimatesChargesAndTotals(t *testing.T) {
	f := newFake().on("POST /delivery-estimates", 200, estimateReply).on("GET /delivery-charge-schedules/current", 200, chargesReply)
	out, err := newGateway(f).BulkQuote(context.Background(), []byte(bulkBody))
	if err != nil || out.Reply.Status != 200 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	var got struct {
		PostalPrefix string `json:"postalPrefix"`
		Lines, Units int
		Delivery     json.RawMessage `json:"delivery"`
		Charges      []struct{ Tier string }
	}
	if err := json.Unmarshal(out.Reply.Body, &got); err != nil {
		t.Fatal(err)
	}
	if got.PostalPrefix != "787" || got.Lines != 2 || got.Units != 150 || string(got.Delivery) != estimateReply {
		t.Fatalf("answer = %s", out.Reply.Body)
	}
	if len(got.Charges) != 2 || got.Charges[0].Tier != "NEXT_DAY" || got.Charges[1].Tier != "STANDARD" {
		t.Fatalf("charges must be listed by tier: %s", out.Reply.Body)
	}
	for _, c := range f.calls {
		if c.IdempotencyKey != "" {
			t.Fatalf("a quote mints no key: %+v", c)
		}
	}
}

func TestBulkQuoteLeavesChargesEmptyWhenTheScheduleCannotBeRead(t *testing.T) {
	for _, f := range []*fakeUp{
		newFake().on("POST /delivery-estimates", 200, estimateReply),
		newFake().on("POST /delivery-estimates", 200, estimateReply).fail("GET /delivery-charge-schedules/current", errors.New("down")),
	} {
		out, err := newGateway(f).BulkQuote(context.Background(), []byte(bulkBody))
		if err != nil || out.Reply.Status != 200 {
			t.Fatalf("out=%+v err=%v", out, err)
		}
		var got struct{ Charges []json.RawMessage }
		if json.Unmarshal(out.Reply.Body, &got) != nil || got.Charges == nil || len(got.Charges) != 0 {
			t.Fatalf("charges must be an empty list: %s", out.Reply.Body)
		}
	}
}

func TestBulkQuoteRelaysAnUpstreamProblemAndEdgeFailures(t *testing.T) {
	f := newFake().on("POST /delivery-estimates", 422, `{"type":"/problems/validation-failed"}`)
	out, err := newGateway(f).BulkQuote(context.Background(), []byte(bulkBody))
	if err != nil || out.Reply.Status != 422 || string(out.Reply.Body) != `{"type":"/problems/validation-failed"}` || len(f.calls) != 1 {
		t.Fatalf("out=%+v err=%v calls=%d", out, err, len(f.calls))
	}
	f = newFake().fail("POST /delivery-estimates", context.DeadlineExceeded)
	if _, err = newGateway(f).BulkQuote(context.Background(), []byte(bulkBody)); !errors.Is(err, composition.ErrUpstreamTimeout) {
		t.Fatalf("err = %v", err)
	}
	f = newFake().on("POST /delivery-estimates", 200, `not json`)
	if _, err = newGateway(f).BulkQuote(context.Background(), []byte(bulkBody)); !errors.Is(err, composition.ErrUpstreamUnavailable) {
		t.Fatalf("an unreadable estimate must not be relayed as a quote: %v", err)
	}
}

func TestBulkQuoteValidation(t *testing.T) {
	bodies := []string{
		``, `{}`, `{"postalPrefix":"787"}`, `{"items":[{"catalogItemId":"p1","quantity":1}]}`,
		`{"postalPrefix":"7 8;7","items":[{"catalogItemId":"p1","quantity":1}]}`,
		`{"postalPrefix":"787","items":[{"catalogItemId":"p1","quantity":0}]}`,
		`{"postalPrefix":"787","items":[{"catalogItemId":"p1","quantity":1},{"catalogItemId":"p1","quantity":1}]}`,
		`{"postalPrefix":"787","items":[{"catalogItemId":"p1","quantity":1}],"tiers":["CONSOLIDATED"]}`,
	}
	for _, b := range bodies {
		f := newFake()
		if _, err := newGateway(f).BulkQuote(context.Background(), []byte(b)); !errors.Is(err, composition.ErrInvalid) || len(f.calls) != 0 {
			t.Errorf("%.60q: err=%v calls=%d", b, err, len(f.calls))
		}
	}
}
