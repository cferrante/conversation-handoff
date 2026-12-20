package facts_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/cferrante/conversation-handoff/internal/facts"
	"github.com/cferrante/conversation-handoff/internal/testdb"
)

// brands makes one tenant with two brands.
func brands(t *testing.T, db *pgxpool.Pool) (tenant, first, second uuid.UUID) {
	t.Helper()
	tenant, first, second = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	exec(t, db, "insert into tenants (id, name) values ($1, 't')", tenant)
	for _, b := range []uuid.UUID{first, second} {
		exec(t, db, "insert into brands (id, tenant_id, name) values ($1, $2, 'b')", b, tenant)
	}
	return tenant, first, second
}

func exec(t *testing.T, db *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%.80s: %v", sql, err)
	}
}

const insert = "insert into brand_facts (id, tenant_id, brand_id, name, body) values ($1, $2, $3, $4, $5)"

func add(t *testing.T, db *pgxpool.Pool, tenant, brand uuid.UUID, name, body string) {
	t.Helper()
	exec(t, db, insert, uuid.Must(uuid.NewV7()), tenant, brand, name, body)
}

// Criterion 8, the reading part: all of one brand's facts and none of another's, always in the
// same order, so the same question makes the same request.
func TestABrandsFactsAreAllReadAndNoOthers(t *testing.T) {
	db := testdb.Migrated(t)
	tenant, first, second := brands(t, db)
	add(t, db, tenant, first, "returns", "Within 30 days.")
	add(t, db, tenant, first, "hours", "9 to 6.")
	add(t, db, tenant, second, "hours", "Always open.")
	got, err := facts.ForBrand(context.Background(), db, first)
	want := []facts.Fact{{Name: "hours", Body: "9 to 6."}, {Name: "returns", Body: "Within 30 days."}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ForBrand = %+v, %v; want %+v", got, err, want)
	}
}

func TestABrandWithNoFactsHasNone(t *testing.T) {
	db := testdb.Migrated(t)
	_, first, _ := brands(t, db)
	if got, err := facts.ForBrand(context.Background(), db, first); err != nil || len(got) != 0 {
		t.Errorf("ForBrand = %+v, %v; want no facts and no error", got, err)
	}
}

// Criterion 17, the limit: facts over it are an error that names it, never a part of them. The
// length is counted in characters, not bytes, and includes the names.
func TestTooManyFactsAreAnErrorThatNamesTheLimit(t *testing.T) {
	db := testdb.Migrated(t)
	tenant, first, second := brands(t, db)
	add(t, db, tenant, first, "a", strings.Repeat("é", 999))
	add(t, db, tenant, first, "b", strings.Repeat("é", 999)) // 2,000 with the names
	if got, err := facts.ForBrand(context.Background(), db, first); err != nil || len(got) != 2 {
		t.Errorf("at the limit: %d facts, %v; want both", len(got), err)
	}
	add(t, db, tenant, second, "a", strings.Repeat("é", 999))
	add(t, db, tenant, second, "b", strings.Repeat("é", 1000)) // 2,001
	got, err := facts.ForBrand(context.Background(), db, second)
	if err == nil || !strings.Contains(err.Error(), "2000") || got != nil {
		t.Errorf("over the limit: %d facts, error %v; want none, and an error that names 2000", len(got), err)
	}
}

// An answer names its facts, so a name must point to one fact of the brand and can't be empty.
func TestAFactsNameIsUniqueInItsBrandAndNotEmpty(t *testing.T) {
	ctx := context.Background()
	db := testdb.Migrated(t)
	tenant, first, second := brands(t, db)
	try := func(brand uuid.UUID, name, body string) string {
		_, err := db.Exec(ctx, insert, uuid.Must(uuid.NewV7()), tenant, brand, name, body)
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			return pg.Code
		}
		if err != nil {
			return err.Error()
		}
		return "saved"
	}
	for _, c := range []struct {
		what       string
		brand      uuid.UUID
		name, body string
		want       string
	}{
		{"a first fact", first, "hours", "9 to 6.", "saved"},
		{"the same name again", first, "hours", "Closed.", "23505"},
		{"the same name in another brand", second, "hours", "Closed.", "saved"},
		{"no name", first, "", "Closed.", "23514"},
		{"a name of spaces", first, "  ", "Closed.", "23514"},
		{"no text", first, "parking", "", "23514"},
	} {
		if got := try(c.brand, c.name, c.body); got != c.want {
			t.Errorf("%s: %s; want %s", c.what, got, c.want)
		}
	}
}
