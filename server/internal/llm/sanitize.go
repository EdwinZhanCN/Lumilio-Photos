package llm

import (
	"errors"
	"fmt"
)

// ErrProviderRequest is the one error that crosses the LLM boundary. SDK
// errors may carry raw response bodies, echoed request headers, prompts or the
// key, so only this classification and the operation name are kept (INV-65).
var ErrProviderRequest = errors.New("llm provider request failed")

// Sanitize is the one place a provider error passes. A nil error stays nil.
// An error that is, or wraps, one of keep (the caller's context cancellations)
// is returned as that value alone. Any other becomes ErrProviderRequest naming
// only the operation; the original text is dropped.
func Sanitize(operation string, err error, keep ...error) error {
	if err == nil {
		return nil
	}
	for _, k := range keep {
		if errors.Is(err, k) {
			return k
		}
	}
	return fmt.Errorf("%w during %s", ErrProviderRequest, operation)
}
