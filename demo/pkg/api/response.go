package api

// APIResponse is the standard success envelope.
type APIResponse[T any] struct {
	Success bool   `json:"success" example:"true"`
	Message string `json:"message,omitempty"`
	Result  T      `json:"result"`
}

// APIMessage is a bodyless success or informational response.
type APIMessage struct {
	Success bool   `json:"success" example:"true"`
	Message string `json:"message"`
}

// APIError is the standard error envelope.
type APIError struct {
	Success   bool   `json:"success" example:"false"`
	ErrorCode string `json:"errorCode" example:"NOT_FOUND"`
	Message   string `json:"message" example:"not found"`
}

// PaginatedContent wraps a page of results with pagination metadata.
type PaginatedContent[T any] struct {
	APIResponse[T]
	Total     int64 `json:"total"`
	Page      int64 `json:"page"`
	PerPage   int64 `json:"perPage"`
	TotalPage int64 `json:"totalPage"`
}
