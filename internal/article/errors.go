package article

import "errors"

var (
	ErrInvalid           = errors.New("invalid input")
	ErrNotFound          = errors.New("not found")
	ErrAuthorNotFound    = errors.New("author not found")
	ErrSearchUnavailable = errors.New("search unavailable")
)