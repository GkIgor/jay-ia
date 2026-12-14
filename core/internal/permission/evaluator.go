package permission

import (
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/GkIgor/jay-ia/core/internal/storage"
)

type AccessRequest struct {
	RequesterID     string
	ResourceOwnerID string
	TargetScope     storage.RuleScope
	ResourceID      string
	RequestedAction storage.PermissionAction
}

type Evaluator struct {
	regexCache sync.Map
}

func NewEvaluator() *Evaluator {
	return &Evaluator{}
}

func (e *Evaluator) Evaluate(rules []*storage.SharedRule, req AccessRequest) (bool, error) {
	cleanRequester := strings.TrimSpace(req.RequesterID)
	cleanOwner := strings.TrimSpace(req.ResourceOwnerID)
	cleanResource := strings.TrimSpace(req.ResourceID)

	if cleanRequester == "" || cleanOwner == "" || cleanResource == "" {
		return false, ErrInvalidArgument
	}

	if cleanRequester == cleanOwner {
		return true, nil
	}

	for _, rule := range rules {
		if e.applies(rule, req.TargetScope, cleanResource) && (rule.AllowedActions&req.RequestedAction) == req.RequestedAction {
			return true, nil
		}
	}

	return false, nil
}

func (e *Evaluator) SharesMessages(rules []*storage.SharedRule, chatID string) bool {
	for _, rule := range rules {
		if e.applies(rule, storage.ScopeMessages, chatID) && rule.AllowedActions != 0 {
			return true
		}
	}
	return false
}

func (e *Evaluator) applies(rule *storage.SharedRule, scope storage.RuleScope, resourceID string) bool {
	return rule != nil && rule.AllowedActions&^storage.ActionAll == 0 &&
		(rule.TargetScope == storage.ScopeAll || rule.TargetScope == scope) &&
		e.matchPattern(rule.MatchType, rule.Pattern, resourceID)
}

func (e *Evaluator) matchPattern(matchType storage.MatchType, pattern string, resourceID string) bool {
	cleanPattern := strings.TrimSpace(pattern)
	if cleanPattern == "" {
		return false
	}

	switch matchType {
	case storage.MatchExact:
		return cleanPattern == resourceID

	case storage.MatchPrefix:
		return strings.HasPrefix(resourceID, cleanPattern)

	case storage.MatchWildcard:
		matched, err := filepath.Match(cleanPattern, resourceID)
		if err != nil {
			return false
		}
		return matched

	case storage.MatchRegex:
		var re *regexp.Regexp
		if cached, ok := e.regexCache.Load(cleanPattern); ok {
			re = cached.(*regexp.Regexp)
		} else {
			compiled, err := regexp.Compile(cleanPattern)
			if err != nil {

				return false
			}
			e.regexCache.Store(cleanPattern, compiled)
			re = compiled
		}
		return re.MatchString(resourceID)

	default:
		return false
	}
}
