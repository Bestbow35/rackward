//go:build upgradetest

package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/pressly/goose/v3"
)

// Built with -tags upgradetest only (M19's live check): a migration that
// always fails, so an upgrade to this binary must roll back.
func init() {
	extraMigrations = append(extraMigrations, goose.NewGoMigration(99999,
		&goose.GoFunc{RunTx: func(context.Context, *sql.Tx) error {
			return errors.New("upgradetest: this build's migration fails on purpose")
		}}, nil))
}
