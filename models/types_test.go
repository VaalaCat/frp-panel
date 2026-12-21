package models

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGormArrayScan(t *testing.T) {
	t.Run("accepts bytes", func(t *testing.T) {
		var got GormArray[string]
		require.NoError(t, got.Scan([]byte(`["10.99.78.1","10.99.78.21"]`)))
		require.Equal(t, GormArray[string]{"10.99.78.1", "10.99.78.21"}, got)
	})

	t.Run("accepts string", func(t *testing.T) {
		var got GormArray[string]
		require.NoError(t, got.Scan(`["10.99.78.1","10.99.78.21"]`))
		require.Equal(t, GormArray[string]{"10.99.78.1", "10.99.78.21"}, got)
	})

	t.Run("returns error on nil instead of panicking", func(t *testing.T) {
		// GORM bypasses Scan(nil) by zeroing nil columns directly; direct
		// database/sql callers receive a fail-fast error rather than a panic.
		var got GormArray[string]
		err := got.Scan(nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unsupported JSON scan type")
	})

	t.Run("returns error on unsupported type instead of panicking", func(t *testing.T) {
		var got GormArray[string]
		err := got.Scan(123)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unsupported JSON scan type")
	})

	t.Run("returns error on invalid JSON", func(t *testing.T) {
		var got GormArray[string]
		require.Error(t, got.Scan(`{not-json`))
	})
}

func TestJSONScan(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}

	t.Run("accepts bytes", func(t *testing.T) {
		var got JSON[payload]
		require.NoError(t, got.Scan([]byte(`{"Data":{"name":"ok"}}`)))
		require.Equal(t, "ok", got.Data.Name)
	})

	t.Run("accepts string", func(t *testing.T) {
		var got JSON[payload]
		require.NoError(t, got.Scan(`{"Data":{"name":"from-text"}}`))
		require.Equal(t, "from-text", got.Data.Name)
	})

	t.Run("returns error on nil instead of panicking", func(t *testing.T) {
		// GORM bypasses Scan(nil) by zeroing nil columns directly; direct
		// database/sql callers receive a fail-fast error rather than a panic.
		var got JSON[payload]
		err := got.Scan(nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unsupported JSON scan type")
	})

	t.Run("returns error on unsupported type instead of panicking", func(t *testing.T) {
		var got JSON[payload]
		err := got.Scan(42)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unsupported JSON scan type")
	})

	t.Run("returns error on invalid JSON", func(t *testing.T) {
		var got JSON[payload]
		require.Error(t, got.Scan(``))
	})
}

func TestSQLiteSingleConnJSONAndArrayTextScan(t *testing.T) {
	type record struct {
		ID   uint                    `gorm:"primaryKey"`
		ACL  JSON[struct{ OK bool }] `gorm:"type:text"`
		Tags GormArray[string]       `gorm:"type:varchar(255)"`
	}

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = pool.Close() })

	require.NoError(t, db.AutoMigrate(&record{}))
	require.NoError(t, db.Exec(
		"INSERT INTO records (id, acl, tags) VALUES (?, ?, ?)",
		1, `{"Data":{"OK":true}}`, `["a","b"]`,
	).Error)

	// Row 2 stores a valid JSON number (type mismatch for struct target).
	require.NoError(t, db.Exec(
		"INSERT INTO records (id, acl, tags) VALUES (?, ?, ?)",
		2, 123, `["x"]`,
	).Error)
	// Row 3 stores SQL NULL; GORM zeroes fields directly without invoking Scan(nil).
	require.NoError(t, db.Exec(
		"INSERT INTO records (id, acl, tags) VALUES (?, NULL, NULL)",
		3,
	).Error)
	// Row 4 reproduces the exact production trigger: empty TEXT value in a JSON column.
	require.NoError(t, db.Exec(
		"INSERT INTO records (id, acl, tags) VALUES (?, ?, ?)",
		4, ``, `[]`,
	).Error)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	var okRec record
	require.NoError(t, db.WithContext(ctx).First(&okRec, 1).Error)
	require.True(t, okRec.ACL.Data.OK)
	require.Equal(t, GormArray[string]{"a", "b"}, okRec.Tags)

	var mismatchRec record
	err = db.WithContext(ctx).First(&mismatchRec, 2).Error
	require.Error(t, err)
	require.Contains(t, err.Error(), "cannot unmarshal number")

	var nullRec record
	require.NoError(t, db.WithContext(ctx).First(&nullRec, 3).Error)
	require.False(t, nullRec.ACL.Data.OK)
	require.Nil(t, nullRec.Tags)

	var emptyRec record
	err = db.WithContext(ctx).First(&emptyRec, 4).Error
	require.Error(t, err)
	require.Contains(t, err.Error(), "unexpected end of JSON input")

	// Pool must remain usable immediately after scan errors.
	var check record
	require.NoError(t, db.WithContext(ctx).First(&check, 1).Error)
	require.Equal(t, uint(1), check.ID)
}
