package crud

import (
	"context"

	"github.com/gin-gonic/gin"
)

type authorizationKey struct{}

// hookContext is the context of the write transaction, which hooks see as
// tx.Statement.Context. It carries the request's values but not its
// cancellation (a write that has started still completes when the client goes
// away, as before), plus the caller's Authorization header, for hooks that read
// another service on the caller's behalf (see Authorization).
func hookContext(c *gin.Context) context.Context {
	ctx := context.WithoutCancel(c.Request.Context())
	return context.WithValue(ctx, authorizationKey{}, c.GetHeader("Authorization"))
}

// Authorization returns the caller's Authorization header inside a
// CreateHook, UpdateHook or AfterHook ("" when tx was not started by a crud
// handler). Forward it unchanged; never log it.
func Authorization(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	s, _ := ctx.Value(authorizationKey{}).(string)
	return s
}
