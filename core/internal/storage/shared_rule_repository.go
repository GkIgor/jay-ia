package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type RuleScope int

const (
	ScopeAll      RuleScope = 0
	ScopeChats    RuleScope = 1
	ScopeMessages RuleScope = 2
	ScopeTools    RuleScope = 3
)

type MatchType int

const (
	MatchExact    MatchType = 1
	MatchPrefix   MatchType = 2
	MatchWildcard MatchType = 3
	MatchRegex    MatchType = 4
)

type PermissionAction int

const (
	ActionRead    PermissionAction = 1
	ActionWrite   PermissionAction = 2
	ActionExecute PermissionAction = 4
	ActionAdmin   PermissionAction = 8
	ActionAll     PermissionAction = 15
)

type SharedRule struct {
	ID             int64
	RegistrationID string
	TargetScope    RuleScope
	Pattern        string
	MatchType      MatchType
	AllowedActions PermissionAction
	CreatedAt      string
}

type SharedRuleRepository struct {
	db *sql.DB
}

func NewSharedRuleRepository(db *sql.DB) (*SharedRuleRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}
	return &SharedRuleRepository{db: db}, nil
}

func (r *SharedRuleRepository) ReplaceRules(registrationID string, rules []SharedRule) (int, error) {
	count, _, err := r.replaceRules(registrationID, rules, nil)
	return count, err
}

func (r *SharedRuleRepository) ReplaceRulesIfRevision(registrationID string, rules []SharedRule, revision int64) (int, int64, error) {
	return r.replaceRules(registrationID, rules, &revision)
}

func (r *SharedRuleRepository) replaceRules(registrationID string, rules []SharedRule, expected *int64) (int, int64, error) {
	cleanRegID := strings.TrimSpace(registrationID)
	if cleanRegID == "" {
		return 0, 0, ErrInvalidArgument
	}

	for _, rule := range rules {
		if strings.TrimSpace(rule.Pattern) == "" {
			return 0, 0, ErrInvalidArgument
		}
	}

	tx, err := r.db.Begin()
	if err != nil {
		return 0, 0, fmt.Errorf("storage: failed to start sharing rule replacement transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	deleteQuery := "DELETE FROM shared_rules WHERE registration_id = ?"
	args := []any{cleanRegID}
	if expected != nil {
		// Check the revision in the first write so SQLite holds the write lock during the comparison.
		deleteQuery += " AND ? = (SELECT COALESCE(MAX(id), 0) FROM shared_rules WHERE registration_id = ?)"
		args = append(args, *expected, cleanRegID)
	}
	deleted, err := tx.Exec(deleteQuery, args...)
	if err != nil {
		return 0, 0, mapSharedRuleError(err)
	}
	if expected != nil {
		count, err := deleted.RowsAffected()
		if err != nil {
			return 0, 0, err
		}
		if *expected != 0 && count == 0 {
			return 0, 0, ErrSharedRulesConflict
		}
		if *expected == 0 {
			var current int64
			err := tx.QueryRow("SELECT COALESCE(MAX(id), 0) FROM shared_rules WHERE registration_id = ?", cleanRegID).Scan(&current)
			if err != nil {
				return 0, 0, err
			}
			if current != 0 {
				return 0, 0, ErrSharedRulesConflict
			}
		}
	}

	queryInsert := `
		INSERT INTO shared_rules (registration_id, target_scope, pattern, match_type, allowed_actions)
		VALUES (?, ?, ?, ?, ?);
	`
	var revision int64
	for _, rule := range rules {
		matchType := rule.MatchType
		if matchType == 0 {
			matchType = MatchExact
		}
		allowedActions := rule.AllowedActions
		if allowedActions == 0 {
			allowedActions = ActionRead
		}

		inserted, err := tx.Exec(queryInsert, cleanRegID, rule.TargetScope, strings.TrimSpace(rule.Pattern), matchType, allowedActions)
		if err != nil {
			return 0, 0, mapSharedRuleError(err)
		}
		revision, err = inserted.LastInsertId()
		if err != nil {
			return 0, 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("storage: failed to commit sharing rule replacement transaction: %w", err)
	}

	return len(rules), revision, nil
}

func (r *SharedRuleRepository) ListByRegistration(registrationID string) ([]*SharedRule, error) {
	cleanRegID := strings.TrimSpace(registrationID)
	if cleanRegID == "" {
		return nil, ErrInvalidArgument
	}

	query := `
		SELECT id, registration_id, target_scope, pattern, match_type, allowed_actions, created_at
		FROM shared_rules
		WHERE registration_id = ?
		ORDER BY id ASC;
	`
	rows, err := r.db.Query(query, cleanRegID)
	if err != nil {
		return nil, fmt.Errorf("storage: failed to list sharing rules for %s: %w", cleanRegID, err)
	}
	defer rows.Close()

	rules := []*SharedRule{}
	for rows.Next() {
		var rule SharedRule
		err := rows.Scan(
			&rule.ID, &rule.RegistrationID, &rule.TargetScope, &rule.Pattern,
			&rule.MatchType, &rule.AllowedActions, &rule.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("storage: failed to scan sharing rule row: %w", err)
		}
		rules = append(rules, &rule)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("storage: failed to iterate over sharing rule rows: %w", err)
	}

	return rules, nil
}

func (r *SharedRuleRepository) DeleteByRegistration(registrationID string) error {
	cleanRegID := strings.TrimSpace(registrationID)
	if cleanRegID == "" {
		return ErrInvalidArgument
	}

	query := `DELETE FROM shared_rules WHERE registration_id = ?;`
	_, err := r.db.Exec(query, cleanRegID)
	if err != nil {
		return mapSharedRuleError(err)
	}

	return nil
}

func mapSharedRuleError(err error) error {
	techErr := translateSQLiteError(err)
	switch {
	case errors.Is(techErr, ErrForeignKeyViolation):
		return ErrInvalidRegistration
	default:
		return techErr
	}
}
