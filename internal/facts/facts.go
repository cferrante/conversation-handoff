// Package facts reads what a brand has said about itself, which is all the AI may answer from.
package facts

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Fact is one thing a brand has said about itself. An answer names the facts it used.
type Fact struct {
	Name string
	Body string
}

// MaxTotal is how many characters a brand's facts may hold in all, names included.
const MaxTotal = 2000

// DB is a connection pool or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// ForBrand returns every fact of brand, by name, and no other brand's. Facts longer than
// MaxTotal are an error, never a part of them: a model sent too much may lose some of it without
// saying so, and then answer as if the brand had never said it (decision 011).
func ForBrand(ctx context.Context, db DB, brand uuid.UUID) ([]Fact, error) {
	rows, err := db.Query(ctx, "select name, body from brand_facts where brand_id = $1 order by name", brand)
	if err != nil {
		return nil, fmt.Errorf("facts: read brand %v: %w", brand, err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Fact])
	if err != nil {
		return nil, fmt.Errorf("facts: read brand %v: %w", brand, err)
	}
	total := 0
	for _, f := range all {
		total += utf8.RuneCountInString(f.Name) + utf8.RuneCountInString(f.Body)
	}
	if total > MaxTotal {
		return nil, fmt.Errorf("facts: brand %v has %d characters of facts; the limit is %d", brand, total, MaxTotal)
	}
	return all, nil
}
