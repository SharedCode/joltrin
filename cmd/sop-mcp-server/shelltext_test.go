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
	`dropdb --help`,
	`dropdb --version`,
	`dropdb --help 2>&1 | head -20`,
	`terraform destroy --help`,
	`kubectl delete namespace --help`,
	`which dropdb`,
	`type dropdb && dropdb --version`,
	`command -v dropdb`,
	`man dropdb`,
	`man 1 dropdb`,
	`brew info dropdb`,
	`echo done # dropdb prod`,
	"# look for dropdb prod\nls",
	`find . -name 'dropdb*' -type f`,
	`jq '.dropdb' f.json`,
	`sed -n '1,5p' dropdb.md`,
	`sed -n 20p dropdb.md`,
	`sed -n '20,$p' dropdb.md | head`,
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
	`dropdb prod --help`,
	`dropdb --help; dropdb prod`,
	`dropdb --help prod`,
	`dropdb "--help" prod`,
	`dropdb --helpme`,
	`terraform destroy -auto-approve --help`,
	`terraform destroy x --help`,
	`./dropdb --help prod`,
	`command dropdb prod`,
	`command -p dropdb prod`,
	`command -v dropdb && dropdb prod`,
	`command -v $(dropdb prod)`,
	`man -P "dropdb prod" ls`,
	`brew install dropdb && dropdb prod`,
	"# look\ndropdb prod",
	"# look \\\ndropdb prod",
	`echo a#b; dropdb prod`,
	`echo hi # ; dropdb prod`,
	`echo hi # $(dropdb prod)`,
	`find . -exec dropdb prod ';'`,
	`find . -ok dropdb prod ';'`,
	`find . -"exec"dir dropdb prod ';'`,
	`find . -ex\ec dropdb prod ';'`,
	`find . -{exec,x} dropdb prod ';'`,
	`find . -name x | xargs dropdb`,
	`find / -delete`,
	`find dropdb $ACTION`,
	`find dropdb "$ACTION"`,
	`find dropdb -del*`,
	`find dropdb -delet[e]`,
	`sed -n 1e dropdb`,
	`sed -n 1,5e dropdb`,
	`sed -n '1p;e' dropdb`,
	`sed -n '1e dropdb prod' f`,
	`sed -n '1p;1e dropdb prod' f`,
	`sed '1e dropdb prod' f`,
	`sed -n 1p -e '1e dropdb prod' f`,
	`sed -n 1p "-e" "1e dropdb prod" f`,
	`man "-P dropdb prod" ls`,
	`sed -n 1p f --expression='1e dropdb prod'`,
	`vim -c ':!dropdb prod'`,
	`awk 'BEGIN{system("dropdb prod")}'`,
	`pulumi down -y`,
	`pulumi dn`,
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

func TestShellCommandsLeavesOutCommentsAndRedirectSigns(t *testing.T) {
	for in, want := range map[string]string{
		"ls # x\ncat a":        "ls|cat a",
		"#\ncat a":             "cat a",
		"# x\n# y\ncat a # z":  "cat a",
		"ls # x\n\ncat a":      "ls|cat a",
		"dropdb --help 2>&1":   "dropdb --help 2>1",
		"dropdb --help 2>&1|x": "dropdb --help 2>1|x",
	} {
		parts, ok := shellCommands(in)
		if got := strings.Join(parts, "|"); !ok || got != want {
			t.Errorf("%q: got %q %v, want %q", in, got, ok, want)
		}
	}
}

func TestOnlyTextIsQuickOnAHugeCommand(t *testing.T) {
	for _, s := range []string{"<<a\n", "echo x <<'b' \n", "$(", "echo a;", "# a\n"} {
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
