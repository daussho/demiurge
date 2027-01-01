// Package harness defines the session operations required by Demiurge.
package harness

import (
	"context"
	"errors"
)

var (
	ErrUnavailable = errors.New("harness is unavailable")
	ErrNotFound    = errors.New("harness session not found")
	ErrVersion     = errors.New("unsupported harness version")
	ErrInvalidID   = errors.New("invalid harness session ID")
)

type Session struct {
	ID               string
	Title            string
	WorkingDirectory string
}

type Sessions interface {
	NewSessionID() string
	Verify(context.Context) error
	GetSession(context.Context, string) (Session, error)
	CreateSession(context.Context, string, string, string) (Session, error)
}

// Viewer is optional: adapters can provide a short-lived external sign-in URL.
type Viewer interface {
	ViewerURL(context.Context, string) (string, error)
}

type Adapter struct {
	Type        string   `json:"type"`
	InstanceKey string   `json:"instance_key"`
	Client      Sessions `json:"-"`
}
