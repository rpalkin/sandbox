package main

import (
	"context"
	"net/http"
	"net/url"
)

// matched carries the resolved upstream for a single request from the handler
// to the ReverseProxy Director via the request context.
type matched struct {
	upstream *url.URL
	suffix   string
}

type routeKey struct{}

func contextWithRoute(r *http.Request, m matched) context.Context {
	return context.WithValue(r.Context(), routeKey{}, m)
}
