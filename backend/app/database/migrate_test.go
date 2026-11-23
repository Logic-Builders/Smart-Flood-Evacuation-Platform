package database

import (
	"strings"
	"testing"
	"testing/fstest"
)

func files(names ...string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for _, n := range names {
		fsys["migrations/"+n] = &fstest.MapFile{Data: []byte("SELECT 1; -- " + n)}
	}
	return fsys
}

func TestEmbeddedMigrationsAreWellFormed(t *testing.T) {
	ms, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) < 2 {
		t.Fatalf("expected at least the baseline and the road network migration, got %d", len(ms))
	}
	if ms[0].Name != "0001_baseline" || ms[1].Name != "0002_road_network" {
		t.Fatalf("unexpected first migrations: %s, %s", ms[0].Name, ms[1].Name)
	}
	for _, m := range ms {
		if strings.TrimSpace(m.SQL) == "" || len(m.Checksum) != 64 {
			t.Fatalf("migration %s is empty or has no checksum", m.Name)
		}
	}
	// A baseline that quietly dropped things would defeat "migrations never destroy data".
	for _, m := range ms {
		upper := strings.ToUpper(m.SQL)
		for _, banned := range []string{"DROP SCHEMA", "DROP TABLE", "TRUNCATE"} {
			for _, line := range strings.Split(upper, "\n") {
				code := strings.TrimSpace(strings.SplitN(line, "--", 2)[0])
				if strings.HasPrefix(code, banned) && !strings.Contains(code, "IF EXISTS") {
					t.Fatalf("migration %s contains %q", m.Name, banned)
				}
			}
		}
	}
}

func TestParseOrdersByVersion(t *testing.T) {
	ms, err := parse(files("0002_b.sql", "0001_a.sql", "0003_c.sql", "README.md"), "migrations")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 || ms[0].Version != 1 || ms[1].Version != 2 || ms[2].Version != 3 {
		t.Fatalf("wrong order: %+v", ms)
	}
}

func TestParseRejectsBadNumbering(t *testing.T) {
	cases := map[string][]string{
		"gap":               {"0001_a.sql", "0003_c.sql"},
		"starts at two":     {"0002_b.sql"},
		"duplicate":         {"0001_a.sql", "0001_other.sql"},
		"bad name":          {"0001_a.sql", "add_things.sql"},
		"uppercase name":    {"0001_Baseline.sql"},
		"three digit":       {"001_a.sql"},
		"nothing at all":    {},
		"only non sql":      {"notes.txt"},
		"missing extension": {"0001_a"},
	}
	for name, list := range cases {
		if _, err := parse(files(list...), "migrations"); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestChecksumIgnoresLineEndings(t *testing.T) {
	lf := "CREATE TABLE a (\n  id int\n);\n"
	crlf := "CREATE TABLE a (\r\n  id int\r\n);\r\n"
	if Checksum(lf) != Checksum(crlf) {
		t.Fatal("CRLF and LF checkouts must produce the same checksum")
	}
	if Checksum(lf) == Checksum(lf+"-- changed") {
		t.Fatal("a real change must change the checksum")
	}
}
