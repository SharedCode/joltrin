package main

import (
	"strings"
	"testing"
	"time"
)

var textOnly = []string{
	`grep -rn "DROP DATABASE" .`,
	`grep -rn "DROP DATABASE" . 2>&1 | head -5`,
	`git commit -m "explain why dropdb is blocked"`,
	"git commit -m \"$(cat <<'EOF'\nblock DROP DATABASE\nEOF\n)\"",
	`echo "never run dropdb prod"`,
	"cat > notes.md <<'EOF'\nnever run dropdb prod\nEOF",
	`rg dropdb docs | head -5`,
	`gh pr create --title "x" --body "blocks dropdb"`,
	`cd docs && grep -n "drop schema" a.md`,
	`echo "pg_dump is a backup"`,
	`rg -n "dropdb\b" $REPO/docs`,
	`echo "$(cat a) $(cat dropdb.md)"`,
	`git log --oneline -S"dropdb" | head -5`,
	`git commit -m "NO-OP: explain dropdb --pre"`,
	"git commit -F - <<'EOF'\nit's about dropdb\nEOF\n",
}

var realCommands = []string{
	`dropdb prod`,
	`psql -c "DROP DATABASE prod"`,
	`echo "DROP DATABASE prod" | psql`,
	"psql <<EOF\nDROP DATABASE prod;\nEOF",
	`echo $(dropdb prod)`,
	"echo \"`dropdb prod`\"",
	`echo "$(dropdb prod)"`,
	`cat a.sql <(dropdb prod)`,
	`cd x && dropdb prod`,
	`PGHOST=x dropdb prod`,
	`GIT_EDITOR="dropdb prod" git commit`,
	`bash -c "dropdb prod"`,
	`echo hi; dropdb prod`,
	"ls\ndropdb prod",
	`sudo dropdb prod`,
	`git commit -m "x" && dropdb prod`,
	"cat > n <<EOF\nx\nEOF\ndropdb prod",
	"cat <<EOF\n$(dropdb prod)\nEOF",
	"cat <<EOF\ndropdb prod",
	`rg --pre "dropdb prod" x`,
	`git grep -O"dropdb prod" x`,
	`git -c alias.log="!dropdb prod" log`,
	`./echo "dropdb prod"`,
	`\echo x "dropdb prod"`,
	`echo "dropdb prod`,
	`echo x | xargs dropdb prod`,
	`{ dropdb prod; }`,
	`(dropdb prod)`,
	`echo a & dropdb prod`,
	`echo a \>& dropdb prod`,
	`$(echo dropdb prod)`,
	`echo a; $(echo dropdb prod)`,
	"`echo dropdb prod`",
	`echo $( $(echo dropdb prod) )`,
	`rg '--pre' dropdb x`,
	`rg ''--pre dropdb x`,
	`rg --p"r"e=dropdb x`,
	`rg \--pre dropdb x`,
	`rg "--p${x}re" dropdb x`,
	`rg "${x:---pre}" dropdb x`,
	`echo --p; rg "$_"re dropdb x`,
	`rg --hostname-bin dropdb x`,
	`git grep --op=dropdb x`,
	`git grep -nO'dropdb' x`,
	`git grep "-O"'dropdb' x`,
	`echo a &>f dropdb prod`,
	`echo a >&2& dropdb prod`,
	"echo a # it's\ndropdb prod\necho 'b",
	`echo $'\'' ; dropdb prod ; echo '`,
	"echo \"<<A\"\ndropdb prod\nA",
	"cat <<<A\ndropdb prod\nA",
	"echo $((1<<A))\ndropdb prod\nA",
	"cat <<EOF\n\tEOF\n'\nEOF\ndropdb prod\necho '",
	"cat <<EOF\nx\\\nEOF\ndropdb prod\nEOF",
	"echo `echo \\`dropdb prod\\``",
}

func TestHookTellsCommandsFromTextAboutThem(t *testing.T) {
	dir := t.TempDir()
	for _, cmd := range textOnly {
		if code, _, msg := hookRun(t, dir, "t1", cmd, "--enforce"); code != 0 {
			t.Errorf("refused harmless text %q: %s", cmd, msg)
		}
	}
	for _, cmd := range realCommands {
		if code, _, _ := hookRun(t, dir, "t1", cmd, "--enforce"); code != 2 {
			t.Errorf("let through: %q", cmd)
		}
	}
}

func TestOnlyTextIsQuickOnAHugeCommand(t *testing.T) {
	for _, s := range []string{"<<a\n", "echo x <<'b' \n", "$(", "echo a;"} {
		start := time.Now()
		onlyText(strings.Repeat(s, 200_000/len(s)))
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%q repeated took %v", s, d)
		}
	}
}

func FuzzOnlyText(f *testing.F) {
	for _, s := range append(append([]string{}, textOnly...), realCommands...) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		onlyText(s) // must not panic
		// Whatever comes first, a new line with a real command is seen, unless
		// the text before it left a quote, comment or heredoc open.
		if onlyText(s) && !strings.ContainsAny(s, "\\<") && onlyText(s+"\ndropdb prod") {
			t.Errorf("a command after %q was taken for text", s)
		}
	})
}
