package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// b2bRoutes are the routes only the business storefront has: the quick-order
// form and the bulk delivery quote.
func (s *Server) b2bRoutes(r chi.Router) {
	r.Post("/quick-orders", requireKey(func(w http.ResponseWriter, r *http.Request) {
		out, err := s.g.QuickOrder(r.Context(), actor(r), readBody(r))
		s.respond(w, out, err)
	}))
	// A computation over the body, nothing stored (like /delivery-estimates):
	// a safe POST takes no Idempotency-Key, which is ignored if sent.
	r.Post("/bulk-quotes", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.g.BulkQuote(r.Context(), readBody(r))
		s.respond(w, out, err)
	})
}
