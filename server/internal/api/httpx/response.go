package httpx

// SuccessResponse is the body of an operation that reports only that it
// succeeded.
type SuccessResponse struct {
	Message string `json:"message" example:"Operation completed successfully"`
}
