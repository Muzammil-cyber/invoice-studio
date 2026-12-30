package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"invoice-studio/api/internal/ai"
	"invoice-studio/api/internal/assistant"
)

// A failed AI call says what happened, and never with 502 or 504, whose body a
// proxy replaces with its own page.
func TestAIProviderErrorStatuses(t *testing.T) {
	for kind, want := range map[ai.ErrorKind]int{
		ai.ErrBilling: http.StatusPaymentRequired, ai.ErrRateLimit: http.StatusTooManyRequests,
		ai.ErrRefused: http.StatusUnprocessableEntity, ai.ErrBadOutput: http.StatusUnprocessableEntity,
		ai.ErrTimeout: http.StatusServiceUnavailable, ai.ErrAuth: http.StatusServiceUnavailable,
		ai.ErrBadRequest: http.StatusServiceUnavailable, ai.ErrUnavailable: http.StatusServiceUnavailable,
	} {
		for _, err := range []error{
			&assistant.Error{Kind: assistant.Provider, Cause: kind, Message: "why"},
			&ai.Error{Kind: kind, Message: "why"},
		} {
			var got huma.StatusError
			if !errors.As(aiErr(err), &got) || got.GetStatus() != want || got.Error() != "why" {
				t.Errorf("%s: %v, want %d", kind, aiErr(err), want)
			}
		}
	}
}
