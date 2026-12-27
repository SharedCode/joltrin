package main

import (
	"strings"
	"testing"
)

func TestABackupCountsOnlyForItsOwnDatabase(t *testing.T) {
	const check = "pg_restore --list b.dump"
	for _, c := range []struct {
		name  string
		lines []string // the last one drops
		want  int
	}{
		{"same", []string{"pg_dump -Fc prod > b.dump", check, "dropdb prod"}, 0},
		{"another", []string{"pg_dump -Fc other > b.dump", check, "dropdb prod"}, 2},
		{"another, in SQL", []string{"pg_dump -Fc other > b.dump", check, `psql -c 'DROP DATABASE IF EXISTS "prod"'`}, 2},
		{"same, in SQL", []string{"pg_dump -Fc prod > b.dump", check, `psql -c 'drop database PROD;'`}, 0},
		{"second drop", []string{"pg_dump -Fc prod > b.dump", check, "dropdb prod", "dropdb staging"}, 2},
		{"second drop on one line", []string{"pg_dump -Fc prod > b.dump", check, "dropdb prod && dropdb staging"}, 2},
		{"both backed up", []string{"pg_dump -Fc a > a.dump", "pg_restore --list a.dump", "pg_dump -Fc b > b.dump", check, "dropdb a && dropdb b"}, 0},
		{"the right one is not checked", []string{"pg_dump -Fc other > o.dump", check, "pg_dump -Fc prod > b.dump", "dropdb prod"}, 2},
		{"another file is checked", []string{"pg_dump -Fc prod > b.dump", "pg_restore --list old.dump", "dropdb prod"}, 2},
		{"another file, on one line", []string{"pg_dump -Fc prod -f b.dump && pg_restore -l old.dump && dropdb prod"}, 2},
		{"another file, variable drop", []string{"pg_dump -Fc prod > b.dump", "pg_restore --list old.dump", `dropdb "$DB"`}, 2},
		{"another file, then the right one", []string{"pg_dump -Fc prod > b.dump", "pg_restore --list old.dump", check, "dropdb prod"}, 0},
		{"only the other backup is checked", []string{"pg_dump -Fc prod > p.dump", "pg_dump -Fc other > o.dump", "pg_restore --list o.dump", "dropdb prod"}, 2},
		{"the file is written again", []string{"pg_dump -Fc other > b.dump", "pg_dump -Fc prod > b.dump", check, "dropdb prod"}, 0},
		{"another folder name", []string{"pg_dump -Fc prod -f /tmp/x/b.dump", "cd /tmp/x && pg_restore --list ./b.dump", "dropdb prod"}, 0},
		{"file name with a date", []string{"pg_dump -Fc prod > b-$(date +%F).dump", "pg_restore --list b-2026-12-27.dump", "dropdb prod"}, 0},
		{"through gzip", []string{"pg_dump -Fc prod | gzip > b.gz", "gunzip b.gz && pg_restore --list b", "dropdb prod"}, 0},
		{"mongo", []string{"mongodump --db=shop --archive=s.archive", "mongorestore --dryRun --archive=s.archive", `mongosh --eval 'db.dropDatabase()'`}, 0},
		{"mongo, another file", []string{"mongodump --db=shop --archive=s.archive", "mongorestore --dryRun --archive=old.archive", `mongosh --eval 'db.dropDatabase()'`}, 2},
		{"schema only", []string{"pg_dump -Fc -s prod > b.dump", check, "dropdb prod"}, 2},
		{"one table", []string{"pg_dump -Fc -t users prod > b.dump", check, "dropdb prod"}, 2},
		{"everything", []string{"pg_dumpall > all.sql", "validate-backup all.sql", "dropdb prod"}, 0},
		// When a name is not plain text, the hook does not guess.
		{"variable", []string{"pg_dump -Fc $DB > b.dump", check, "dropdb prod"}, 0},
		{"variable drop", []string{"pg_dump -Fc prod > b.dump", check, `dropdb "$DB"`}, 0},
		{"unknown option", []string{"pg_dump --new-thing x prod > b.dump", check, "dropdb prod"}, 0},
		{"mysql", []string{"mysqldump -u root -psecret shop > b.sql", "validate-backup b.sql", "mysqladmin -f drop shop"}, 0},
		{"mysql another", []string{"mysqldump -u root -psecret blog > b.sql", "validate-backup b.sql", "mysql -e 'DROP DATABASE shop'"}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			tempHome(t)
			dir := t.TempDir()
			last := len(c.lines) - 1
			for _, line := range c.lines[:last] {
				if code, _, msg := hookRun(t, dir, "s", line, "--enforce"); code != 0 {
					t.Fatalf("%s: refused: %s", line, msg)
				}
			}
			code, _, msg := hookRun(t, dir, "s", c.lines[last], "--enforce")
			if code != c.want {
				t.Errorf("exit %d, want %d: %s", code, c.want, msg)
			}
		})
	}
}

func TestTheRefusalNamesBothDatabases(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	hookRun(t, dir, "s", "pg_dump -Fc other > b.dump", "--enforce")
	hookRun(t, dir, "s", "pg_restore --list b.dump", "--enforce")
	_, _, msg := hookRun(t, dir, "s", "dropdb prod", "--enforce")
	if want := "This session backed up other, and this command drops prod."; !strings.Contains(msg, want) {
		t.Errorf("no %q in %q", want, msg)
	}
}

func TestTheRefusalNamesTheFileToCheck(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	hookRun(t, dir, "s", "pg_dump -Fc prod > b.dump", "--enforce")
	hookRun(t, dir, "s", "pg_restore --list old.dump", "--enforce")
	_, _, msg := hookRun(t, dir, "s", "dropdb prod", "--enforce")
	if want := "The backup is in b.dump, so check that file."; !strings.Contains(msg, want) {
		t.Errorf("no %q in %q", want, msg)
	}
}

// A session can start on an older version, whose file has fewer lists or none.
func TestStateFromAnOlderVersionStillWorks(t *testing.T) {
	for name, old := range map[string]gateState{
		"steps only": {Steps: []string{"take_backup"}},
		"with calls": {Steps: []string{"take_backup"}, Calls: []string{"c1"}},
		"with of":    {Steps: []string{"take_backup"}, Calls: []string{"c1"}, Of: []string{"prod"}},
		"cut short":  {Steps: []string{"take_backup"}, Calls: []string{}, Of: []string{"a", "b"}, Files: []string{"x", "y"}},
	} {
		t.Run(name, func(t *testing.T) {
			tempHome(t)
			dir := t.TempDir()
			old.Workflow = "db-maintenance"
			if err := saveGateState(dir, hookStateFile(dir, "s", old.Workflow), old); err != nil {
				t.Fatal(err)
			}
			for _, cmd := range []string{"pg_restore --list b.dump", "dropdb prod"} {
				if code, _, msg := hookRun(t, dir, "s", cmd, "--enforce"); code != 0 {
					t.Errorf("%s refused: %s", cmd, msg)
				}
			}
			next := old.with("validate_backup", "c2", "", "")
			if n := len(next.Steps); n != 2 || len(next.Calls) != n || len(next.Of) != n || len(next.Files) != n {
				t.Errorf("lists differ in length: %+v", next)
			}
		})
	}
}

func TestBackupFile(t *testing.T) {
	for in, want := range map[string]string{
		"pg_dump prod > b.dump":                     "b.dump",
		"pg_dump prod >b.dump 2>&1":                 "b.dump",
		"pg_dump prod 2> err.log > out/b.dump":      "b.dump",
		"pg_dump prod 2>err.log":                    "",
		"pg_dump prod -f b.dump > log":              "b.dump",
		"pg_dump prod --file=/x/b.dump":             "b.dump",
		"pg_dump -Fd prod -f dir/":                  "dir",
		`pg_dump prod > "b.dump"`:                   "b.dump",
		"pg_dump prod > b.dump' x":                  "b.dump",
		"pg_dump prod > $F":                         "",
		"pg_dump prod > b-$(date).dump":             "",
		"pg_dump prod > b*":                         "",
		"pg_dump prod | gzip > b.gz":                "",
		"pg_dump prod; ls > x":                      "",
		"pg_dump prod -f b2&&ls":                    "b2",
		"mysqldump -f shop > b.sql":                 "b.sql",
		"mysqldump shop -r b.sql":                   "b.sql",
		"mongodump --archive=a.gz --gzip":           "a.gz",
		"mongodump --archive > a":                   "a",
		"mongodump":                                 "",
		"pg_restore --list b.dump":                  "b.dump",
		"pg_restore -l ./b.dump | head":             "b.dump",
		"pg_restore b.dump --list > toc":            "b.dump",
		"pg_restore -Fc --list 'b.dump' >/dev/null": "b.dump",
		"pg_restore --list -f toc b.dump":           "",
		"pg_restore --list $F":                      "",
		"pg_restore --list < b.dump":                "",
		"mongorestore --dryRun --archive=a.gz":      "a.gz",
		"validate-backup b.sql":                     "",
	} {
		if got := backupFile(in); got != want {
			t.Errorf("backupFile(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDatabaseOf(t *testing.T) {
	for in, want := range map[string]string{
		"pg_dump prod":                        "prod",
		"pg_dump -Fc -h db1 -U me prod":       "prod",
		"pg_dump -d prod -f b.dump":           "prod",
		"pg_dump --dbname=prod -f b":          "prod",
		`pg_dump --dbname="prod" -f b`:        "prod",
		"pg_dump -hdb1 -Fc 'prod'":            "prod",
		"pg_dump postgres://u@h:5432/prod":    "prod",
		"pg_dump postgres://u@h/prod?ssl=1":   "", // the shell may expand the ?
		"pg_dump 'postgres://u@h/prod?ssl=1'": "prod",
		"pg_dump -d 'host=h dbname=prod'":     "",
		"pg_dump":                             "",
		"pg_dump > prod":                      "",
		"pg_dump $DB":                         "",
		"pg_dump pre$DB":                      "",
		"pg_dump `cat db`":                    "",
		"pg_dump -Fc && echo prod":            "",
		"pg_dump --schema-only prod":          "part of prod",
		"pg_dump prod -n public":              "part of prod",
		"pg_dump -as prod":                    "part of prod",
		"pg_dumpall":                          "",
		"mysqldump -uroot -p shop":            "shop",
		"mysqldump shop users":                "part of shop",
		"mysqldump --no-data shop":            "part of shop",
		"mysqldump --databases shop":          "shop",
		"mysqldump --databases a b":           "",
		"mysqldump --all-databases":           "",
		"mongodump --db=shop --archive=x":     "shop",
		"mongodump --db shop":                 "shop",
		"mongodump -d shop -c users":          "part of shop",
		"mongodump":                           "",
		"dropdb prod":                         "prod",
		"dropdb --if-exists -h h prod":        "prod",
		"dropdb prod' && echo 'x":             "prod",
		`dropdb "$DB"`:                        "",
		"dropdb {}":                           "",
		"drop database prod":                  "prod",
		"DROP DATABASE IF EXISTS `prod`;":     "prod",
		"DROP DATABASE prod WITH (FORCE)":     "prod",
		"DROP DATABASE $DB":                   "",
		"DROP DATABASE prod_$X":               "",
		"DROP SCHEMA public CASCADE":          "",
		"mysqladmin -u root -f drop shop":     "shop",
		"mysqladmin drop $DB":                 "",
		"gcloud sql instances delete prod":    "",
	} {
		if got := databaseOf(in); got != want {
			t.Errorf("databaseOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func FuzzDatabaseOf(f *testing.F) {
	f.Add("pg_dump -Fc 'prod' > x")
	f.Add(`mysqldump -p"a b" $X`)
	f.Add("0000 ''") // an empty word
	f.Add("ſ")       // (?i) takes it for an s
	f.Fuzz(func(t *testing.T, s string) {
		for _, tool := range []string{"pg_dump ", "mysqldump ", "mongodump ", "dropdb ", "drop database "} {
			backupFile(tool + s) // must not panic
			got := strings.TrimPrefix(databaseOf(tool+s), "part of ")
			if got != "" && (!databaseName.MatchString(got) || !strings.Contains(strings.NewReplacer("'", "", `"`, "").Replace(s), got)) {
				t.Errorf("databaseOf(%q) = %q", tool+s, got)
			}
		}
	})
}
