package repository

import (
	"testing"
	"testing/fstest"

	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// La derniere migration se lit dans l'ordre numerique, pas alphabetique :
// 10 passe apres 2.
func TestLatestVersionSuitLOrdreNumerique(t *testing.T) {
	fsys := fstest.MapFS{
		"000001_init.up.sql":      {Data: []byte("SELECT 1;")},
		"000001_init.down.sql":    {Data: []byte("SELECT 1;")},
		"000002_users.up.sql":     {Data: []byte("SELECT 1;")},
		"000010_coolify.up.sql":   {Data: []byte("SELECT 1;")},
		"000010_coolify.down.sql": {Data: []byte("SELECT 1;")},
	}
	src, err := iofs.New(fsys, ".")
	if err != nil {
		t.Fatal(err)
	}

	got, err := latestVersion(src)
	if err != nil {
		t.Fatal(err)
	}
	if got != 10 {
		t.Fatalf("derniere version = %d, attendu 10", got)
	}
}
