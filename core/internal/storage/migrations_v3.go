package storage

var migrationV3DDLs = []string{
	`ALTER TABLE tools ADD COLUMN revision TEXT NOT NULL DEFAULT '';`,
	`UPDATE tools SET revision = lower(hex(randomblob(16)));`,
}
