package service

import "errors"

var (
	ErrUserNotFound    = errors.New("user not found")
	ErrModelUnavailable = errors.New("model unavailable")
)
