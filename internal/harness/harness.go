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

// Turn is the latest completed assistant response and its preceding user input.
type Turn struct {
	ID             string
	UserMessage    string
	AssistantFinal string
}

// Turns is an optional capability for decision evaluation.
type Turns interface {
	LatestTurn(context.Context, string) (Turn, error)
}

// Viewer is optional: adapters can provide a short-lived external sign-in URL.
type Viewer interface {
	ViewerURL(context.Context, string) (string, error)
}

// Observation is a normalized event, not a task lifecycle transition.
type Observation struct {
	SessionID string
	Runtime   string // RUNNING, IDLE, ERROR, or empty when unchanged
	Kind      string // PERMISSION or FORM for explicit attention requests
	RequestID string
	Resolved  bool
}

// Snapshot is valid only while the event stream remains connected.
type Snapshot struct {
	Runtime     string
	Permissions []string
	Forms       []string
}

// Monitor is an optional adapter capability. A caller must reconcile after
// each connection and invalidate observations on disconnect.
type Monitor interface {
	Stream(context.Context, func() error, func(Observation)) error
	Snapshot(context.Context, string) (Snapshot, error)
}

type Adapter struct {
	Type        string   `json:"type"`
	InstanceKey string   `json:"instance_key"`
	Client      Sessions `json:"-"`
}
