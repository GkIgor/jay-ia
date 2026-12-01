package service

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/GkIgor/jay-ia/core/internal/permission"
	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

type RegistrationStore interface {
	Upsert(reg storage.Registration) error
	FindByID(id string) (*storage.Registration, error)
	List() ([]*storage.Registration, error)
	Delete(id string) error
}

type SharedRuleStore interface {
	ReplaceRules(registrationID string, rules []storage.SharedRule) (int, error)
	ReplaceRulesIfRevision(registrationID string, rules []storage.SharedRule, revision int64) (int, int64, error)
	ListByRegistration(registrationID string) ([]*storage.SharedRule, error)
}

type RegistrationService struct {
	regRepo   RegistrationStore
	ruleRepo  SharedRuleStore
	evaluator *permission.Evaluator
}

func NewRegistrationService(
	regRepo RegistrationStore,
	ruleRepo SharedRuleStore,
	evaluator *permission.Evaluator,
) (*RegistrationService, error) {
	if regRepo == nil || ruleRepo == nil || evaluator == nil {
		return nil, errors.New("registration_service: dependencies must not be nil")
	}
	return &RegistrationService{
		regRepo:   regRepo,
		ruleRepo:  ruleRepo,
		evaluator: evaluator,
	}, nil
}

func (s *RegistrationService) RegisterClient(ctx context.Context, clientID string, metadataJSON string) (*storage.Registration, error) {
	cleanID := strings.TrimSpace(clientID)
	if cleanID == "" {
		return nil, storage.ErrInvalidArgument
	}

	reg := storage.Registration{
		ID:           cleanID,
		MetadataJSON: metadataJSON,
		Status:       storage.RegistrationActive,
	}

	if err := s.regRepo.Upsert(reg); err != nil {
		return nil, err
	}

	return s.regRepo.FindByID(cleanID)
}

func (s *RegistrationService) UnregisterClient(ctx context.Context, requesterID string, targetID string) error {
	cleanReq := strings.TrimSpace(requesterID)
	cleanTarget := strings.TrimSpace(targetID)
	if cleanReq == "" || cleanTarget == "" {
		return storage.ErrInvalidArgument
	}

	if cleanReq != cleanTarget {
		rules, err := s.ruleRepo.ListByRegistration(cleanTarget)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return err
		}
		allowed, err := s.evaluator.Evaluate(rules, permission.AccessRequest{
			RequesterID:     cleanReq,
			ResourceOwnerID: cleanTarget,
			TargetScope:     storage.ScopeAll,
			ResourceID:      cleanTarget,
			RequestedAction: storage.ActionAdmin,
		})
		if err != nil || !allowed {
			return storage.ErrDeleteRestricted
		}
	}

	return s.regRepo.Delete(cleanTarget)
}

func (s *RegistrationService) UpdateRegistration(ctx context.Context, requesterID string, targetID string, status storage.RegistrationStatus, metadataJSON string) (*storage.Registration, error) {
	cleanReq := strings.TrimSpace(requesterID)
	cleanTarget := strings.TrimSpace(targetID)
	if cleanReq == "" || cleanTarget == "" {
		return nil, storage.ErrInvalidArgument
	}

	if cleanReq != cleanTarget {
		rules, err := s.ruleRepo.ListByRegistration(cleanTarget)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return nil, err
		}
		allowed, err := s.evaluator.Evaluate(rules, permission.AccessRequest{
			RequesterID:     cleanReq,
			ResourceOwnerID: cleanTarget,
			TargetScope:     storage.ScopeAll,
			ResourceID:      cleanTarget,
			RequestedAction: storage.ActionAdmin,
		})
		if err != nil || !allowed {
			return nil, storage.ErrDeleteRestricted
		}
	}

	reg := storage.Registration{
		ID:           cleanTarget,
		Status:       status,
		MetadataJSON: metadataJSON,
	}

	if err := s.regRepo.Upsert(reg); err != nil {
		return nil, err
	}

	return s.regRepo.FindByID(cleanTarget)
}

func (s *RegistrationService) GetRegistration(ctx context.Context, requesterID string, targetID string) (*storage.Registration, error) {
	cleanReq := strings.TrimSpace(requesterID)
	cleanTarget := strings.TrimSpace(targetID)
	if cleanReq == "" || cleanTarget == "" {
		return nil, storage.ErrInvalidArgument
	}

	if cleanReq != cleanTarget {
		rules, err := s.ruleRepo.ListByRegistration(cleanTarget)
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			return nil, storage.ErrNotFound
		}
		allowed, err := s.evaluator.Evaluate(rules, permission.AccessRequest{
			RequesterID:     cleanReq,
			ResourceOwnerID: cleanTarget,
			TargetScope:     storage.ScopeAll,
			ResourceID:      cleanTarget,
			RequestedAction: storage.ActionRead,
		})
		if err != nil || !allowed {

			return nil, storage.ErrNotFound
		}
	}

	return s.regRepo.FindByID(cleanTarget)
}

func (s *RegistrationService) ListRegistrations(ctx context.Context, requesterID string) ([]*storage.Registration, error) {
	if strings.TrimSpace(requesterID) == "" {
		return nil, storage.ErrInvalidArgument
	}
	return s.regRepo.List()
}

func (s *RegistrationService) UpdateSharedRules(_ context.Context, requesterID string, rulesPayload []ipc.SharedRulePayload) (int, error) {
	owner, rules, err := s.prepareSharedRules(requesterID, rulesPayload)
	if err != nil {
		return 0, err
	}
	return s.ruleRepo.ReplaceRules(owner, rules)
}

func (s *RegistrationService) UpdateSharedRulesIfRevision(requesterID string, rulesPayload []ipc.SharedRulePayload, revision string) (int, string, error) {
	if rulesPayload == nil {
		return 0, "", storage.ErrInvalidArgument
	}
	expected, err := strconv.ParseInt(revision, 10, 64)
	if err != nil || expected < 0 || strconv.FormatInt(expected, 10) != revision {
		return 0, "", storage.ErrInvalidArgument
	}
	owner, rules, err := s.prepareSharedRules(requesterID, rulesPayload)
	if err != nil {
		return 0, "", err
	}
	count, current, err := s.ruleRepo.ReplaceRulesIfRevision(owner, rules, expected)
	if err != nil {
		return 0, "", err
	}
	return count, strconv.FormatInt(current, 10), nil
}

func (s *RegistrationService) prepareSharedRules(requesterID string, rulesPayload []ipc.SharedRulePayload) (string, []storage.SharedRule, error) {
	cleanReq := strings.TrimSpace(requesterID)
	if cleanReq == "" {
		return "", nil, storage.ErrInvalidArgument
	}

	_, err := s.regRepo.FindByID(cleanReq)
	if err != nil {
		return "", nil, err
	}

	domainRules := make([]storage.SharedRule, 0, len(rulesPayload))
	for _, rp := range rulesPayload {
		cleanPattern := strings.TrimSpace(rp.Pattern)
		if cleanPattern == "" {
			return "", nil, permission.ErrInvalidArgument
		}
		domainRules = append(domainRules, storage.SharedRule{
			RegistrationID: cleanReq,
			TargetScope:    storage.RuleScope(rp.TargetScope),
			Pattern:        cleanPattern,
			MatchType:      storage.MatchType(rp.MatchType),
			AllowedActions: storage.PermissionAction(rp.AllowedActions),
		})
	}

	return cleanReq, domainRules, nil
}

func (s *RegistrationService) ListSharedRules(requesterID string) (ipc.ListSharedRulesResponse, error) {
	requesterID = strings.TrimSpace(requesterID)
	if requesterID == "" {
		return ipc.ListSharedRulesResponse{}, storage.ErrInvalidArgument
	}
	if _, err := s.regRepo.FindByID(requesterID); err != nil {
		return ipc.ListSharedRulesResponse{}, err
	}
	rules, err := s.ruleRepo.ListByRegistration(requesterID)
	if err != nil {
		return ipc.ListSharedRulesResponse{}, err
	}
	result := make([]ipc.SharedRulePayload, 0, len(rules))
	for _, rule := range rules {
		result = append(result, ipc.SharedRulePayload{
			TargetScope: int(rule.TargetScope), Pattern: rule.Pattern,
			MatchType: int(rule.MatchType), AllowedActions: int(rule.AllowedActions),
		})
	}
	var revision int64
	if len(rules) > 0 {
		revision = rules[len(rules)-1].ID
	}
	return ipc.ListSharedRulesResponse{Rules: result, Revision: strconv.FormatInt(revision, 10)}, nil
}
