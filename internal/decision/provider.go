package decision

import (
	"errors"
	"fmt"
	"strings"
)

const (
	ProviderOllaya              = "ollaya"
	ProviderOpenRouter          = "openrouter"
	ProviderOpenRouterDecisions = "openrouter-decisions"
	ProviderOpenAICompatible    = "openai-compatible"
)

// ProviderConfig selects a backend while keeping monitor and scheduler code
// dependent only on Evaluator.
type ProviderConfig struct {
	Provider     string
	BaseURL      string
	Model        string
	APIKey       string
	MaxTokens    int
	ThinkingMode string
}

// NewEvaluator constructs an implementation of the shared decision interface.
func NewEvaluator(cfg ProviderConfig) (Evaluator, error) {
	switch cfg.Provider {
	case ProviderOllaya:
		if cfg.BaseURL == "" {
			return nil, errors.New("decision base URL is required for Ollaya")
		}
		return New(cfg.BaseURL, cfg.Model, cfg.APIKey)
	case ProviderOpenRouter, ProviderOpenRouterDecisions:
		return NewOpenRouter(cfg.Model, cfg.APIKey)
	case ProviderOpenAICompatible:
		return NewOpenAICompatible(cfg.BaseURL, cfg.Model, cfg.APIKey, cfg.MaxTokens, cfg.ThinkingMode)
	default:
		return nil, fmt.Errorf("unsupported decision provider %q", cfg.Provider)
	}
}

// NormalizeThinkingMode returns one of the supported portable prompt modes.
func NormalizeThinkingMode(mode string) (string, error) {
	if mode == "" {
		return "auto", nil
	}
	switch strings.ToLower(mode) {
	case "auto", "think", "no_think":
		return strings.ToLower(mode), nil
	default:
		return "", errors.New("decision.thinking_mode must be auto, think, or no_think")
	}
}
