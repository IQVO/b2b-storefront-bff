// Package http is the inbound REST adapter: the storefront edge under
// /api/b2b-storefront. It maps routes to use cases, owns the cookie, the
// problem+json shape and the request middleware. It never logs bodies.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// problemBase is the namespace of this service's RFC 9457 `type` URIs.
const problemBase = "/problems/"

type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type problemKind struct {
	status int
	slug   string
	title  string
}

var (
	pMalformed   = problemKind{http.StatusBadRequest, "malformed-request", "Malformed request"}
	pNotFound    = problemKind{http.StatusNotFound, "resource-not-found", "Resource not found"}
	pTooLarge    = problemKind{http.StatusRequestEntityTooLarge, "payload-too-large", "Request body too large"}
	pValidation  = problemKind{http.StatusUnprocessableEntity, "validation-failed", "Validation failed"}
	pNoSession   = problemKind{http.StatusUnprocessableEntity, "session-required", "A shopper session is required"}
	pUnavailable = problemKind{http.StatusServiceUnavailable, "upstream-unavailable", "An upstream service is unavailable; retry with the same action"}
	pTimeout     = problemKind{http.StatusGatewayTimeout, "gateway-timeout", "The request exceeded its time budget"}
	pInternal    = problemKind{http.StatusInternalServerError, "internal-error", "Internal server error"}
	// pRouteNotAllowed stays a 5xx on purpose: the allowlist guards the calls
	// the BFF itself builds towards an upstream (ids are validated before they
	// reach a path), so a refusal is a server-side coding error that must raise
	// the 5xx alerts, never a client fault (403/404 would hide it).
	pRouteNotAllowed = problemKind{http.StatusInternalServerError, "route-not-allowed", "An upstream route is not on the storefront allowlist"}
	// statusClientClosed is the de-facto status for a client that went away.
	pCancelled = problemKind{499, "client-closed-request", "Client closed the request"}
)

func writeProblem(w http.ResponseWriter, k problemKind, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(k.status)
	_ = json.NewEncoder(w).Encode(problem{Type: problemBase + k.slug, Title: k.title, Status: k.status, Detail: detail})
}

// writeError maps a use case failure to its problem. Details never carry
// request or upstream data.
func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, composition.ErrInvalid):
		writeProblem(w, pValidation, strings.TrimPrefix(err.Error(), composition.ErrInvalid.Error()+": "))
	case errors.Is(err, composition.ErrNoSession):
		writeProblem(w, pNoSession, "")
	case errors.Is(err, composition.ErrRouteNotAllowed):
		writeProblem(w, pRouteNotAllowed, "")
	case errors.Is(err, composition.ErrUpstreamTimeout):
		writeProblem(w, pTimeout, "")
	case errors.Is(err, composition.ErrUpstreamUnavailable):
		writeProblem(w, pUnavailable, "")
	case errors.Is(err, context.Canceled):
		writeProblem(w, pCancelled, "")
	default:
		writeProblem(w, pInternal, "")
	}
}
