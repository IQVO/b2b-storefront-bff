package usecases

import (
	"context"
	"errors"
	"testing"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// An order answer of JSON null is no order document: it is reported as an unreadable upstream answer (503), like an
// array, instead of panicking when the tracking is joined into it.
func TestGetOrderOfANullAnswerIsUnavailable(t *testing.T) {
	f := newFake().
		on("GET /orders/o-1", 200, `null`).
		on("GET /orders/o-1/tracking", 200, `{"legs":[]}`)
	_, err := newGateway(f).GetOrder(context.Background(), Actor{}, "o-1")
	if !errors.Is(err, composition.ErrUpstreamUnavailable) {
		t.Fatalf("err = %v, want ErrUpstreamUnavailable", err)
	}
}
