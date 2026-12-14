package storage

import "errors"

var (
	ErrInvalidConfig = errors.New("storage: invalid configuration")

	ErrStorageInitialization = errors.New("storage: failed to initialize storage")

	ErrPragmaFailed = errors.New("storage: failed to apply storage pragmas")

	ErrNilDatabase = errors.New("storage: database must not be nil")

	ErrMigrationFailed = errors.New("storage: migration failed")

	ErrUniqueViolation     = errors.New("storage: unique constraint violation")
	ErrForeignKeyViolation = errors.New("storage: foreign key constraint violation")

	ErrNotFound            = errors.New("storage: record not found")
	ErrAlreadyExists       = errors.New("storage: record already exists")
	ErrInvalidArgument     = errors.New("storage: invalid argument")
	ErrForbidden           = errors.New("storage: resource access denied")
	ErrDeleteRestricted    = errors.New("storage: deletion blocked by an existing dependency")
	ErrInvalidOwner        = errors.New("storage: record owner does not exist")
	ErrInvalidChat         = errors.New("storage: target chat does not exist")
	ErrInvalidRegistration = errors.New("storage: source registration does not exist")
	ErrOwnershipConflict   = errors.New("storage: resource belongs to another registration")
)

var ErrToolChanged = errors.New("tool or its sharing rules changed")

var ErrSharedRulesConflict = errors.New("sharing rules were updated by another client")
