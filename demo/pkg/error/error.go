package apperror

import "net/http"

// Error is a typed domain error carrying an HTTP status and stable code.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e Error) Error() string { return e.Message }

// NotFound reports a missing resource.
func NotFound(message string) Error {
	return Error{Status: http.StatusNotFound, Code: "NOT_FOUND", Message: message}
}

// BadRequest reports invalid input.
func BadRequest(message string) Error {
	return Error{Status: http.StatusBadRequest, Code: "BAD_REQUEST", Message: message}
}

// Internal reports an unexpected failure.
func Internal(message string) Error {
	return Error{Status: http.StatusInternalServerError, Code: "INTERNAL", Message: message}
}
