// Package middleware holds Streamly's HTTP middleware.
package middleware

import "github.com/goravel/framework/contracts/http"

// fn adapts a function to Goravel's Middleware interface.
type fn struct {
	signature string
	handle    func(http.Context)
}

func (m *fn) Signature() string       { return m.signature }
func (m *fn) Handle(ctx http.Context) { m.handle(ctx) }
func newMiddleware(signature string, handle func(http.Context)) http.Middleware {
	return &fn{signature: signature, handle: handle}
}
