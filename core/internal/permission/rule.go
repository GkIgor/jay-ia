package permission

import (
	"path"
	"regexp"
	"strings"

	"github.com/GkIgor/jay-ia/core/internal/storage"
)

func ValidateSharedRule(rule storage.SharedRule) error {
	if rule.TargetScope < storage.ScopeAll || rule.TargetScope > storage.ScopeTools ||
		rule.AllowedActions&^storage.ActionAll != 0 {
		return ErrInvalidArgument
	}

	pattern := strings.TrimSpace(rule.Pattern)
	if pattern == "" {
		return ErrInvalidArgument
	}

	switch rule.MatchType {
	case 0, storage.MatchExact, storage.MatchPrefix:
	case storage.MatchWildcard:
		// path.Match checks the full pattern even after an unmatched chunk.
		if _, err := path.Match(pattern, ""); err != nil {
			return ErrInvalidArgument
		}
	case storage.MatchRegex:
		if _, err := regexp.Compile(pattern); err != nil {
			return ErrInvalidArgument
		}
	default:
		return ErrInvalidArgument
	}

	return nil
}
