package scheduler

import (
	"context"
	"errors"
	"fmt"
)

// ErrUnknownAction is returned for unsupported action types.
var ErrUnknownAction = errors.New("unknown action type")

// RuleSetter is the write path used by schedule actions. It is implemented by
// service.TankCommander, so schedules share its validation and cache coherence.
type RuleSetter interface {
	SetRuleEnabled(ctx context.Context, name string, enabled bool) error
}

// Executor turns an Action into a command.
type Executor struct {
	rules RuleSetter
}

func NewExecutor(rules RuleSetter) *Executor {
	return &Executor{rules: rules}
}

// Execute applies one action.
func (e *Executor) Execute(ctx context.Context, action Action) error {
	switch action.Type {
	case ActionSetRule:
		return e.rules.SetRuleEnabled(ctx, action.Rule, action.Enabled)
	default:
		return fmt.Errorf("%w: %q", ErrUnknownAction, action.Type)
	}
}
