package main

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// A rule matches text, and text is not always a command: searching for "drop
// database" or writing it in a commit message drops nothing. onlyText reports
// that a command line can do no more than print, search or record text, so the
// rules leave it alone. It errs the other way: one program it does not know, in
// any part of the line, and the rules apply to all of it.

var textPrograms = map[string]bool{
	"grep": true, "egrep": true, "fgrep": true, "rg": true, "echo": true, "printf": true, "cat": true, "head": true, "tail": true,
	"wc": true, "cut": true, "tr": true, "uniq": true, "cd": true, "ls": true, "pwd": true, "true": true,
	"which": true, "type": true, "whereis": true, "whatis": true, "jq": true, "find": true,
}

var textSubcommands = map[string]*regexp.Regexp{
	"git": regexp.MustCompile(`^(add|commit|log|grep|show|diff|status)$`),
	"gh":  regexp.MustCompile(`^(pr|issue|release|search)$`),
}

// textShapes are whole commands that only print, from programs that can do more.
// The sed script is line numbers and a p, so it cannot hold the e that runs a
// command, and what follows are file names, never options.
// No word in them may be quoted: a quoted one is cut to _ and could be an option.
var textShapes = regexp.MustCompile(`^(` + strings.Join([]string{
	`(dropdb|createdb|pg_dump|pg_dumpall|pg_restore|psql|mysqladmin|mysqldump) (--help|--version)`,
	`(terraform|tofu|pulumi) [a-z]+ --help`,
	`kubectl delete (ns|namespaces?) --help`,
	`command -[vV] [A-Za-z0-9][\w.-]*`,
	`man( [0-9])? [A-Za-z0-9][\w.-]*`,
	`brew (info|list|search) [A-Za-z0-9][\w.@/-]*`,
	`sed -n [0-9]+(,([0-9]+|\$))?p( [A-Za-z0-9./][\w./-]*)*`,
}, "|") + `)( 2>1)?$`) // shellCommands leaves the & out of 2>&1

var (
	// sedLines is a sed script that prints lines by number. Its quotes do nothing.
	sedLines        = regexp.MustCompile(`\bsed -n '([0-9]+(?:,(?:[0-9]+|\$))?p)'`)
	shellAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	// optionPrograms take an option that runs another program, and runsAnother is
	// that option. Git accepts any clear start of a long one.
	optionPrograms = regexp.MustCompile(`^(rg|find|git\s+(grep|log|show|diff))\b`)
	runsAnother    = regexp.MustCompile(`--pre\b|--hostname-bin|--op|--ext|--textc|-[A-Za-z0-9]*O|-exec|-ok|-delete|-fprint|-fls`)
	// unquote takes out what the shell takes out of a word: quotes, backslashes
	// and variables, which may be empty. What is left of a $ is not followed.
	unquote = regexp.MustCompile(`\\\n|['"\\]|\$([A-Za-z0-9][A-Za-z0-9_]*|[@*#?!]|\{[A-Za-z0-9][A-Za-z0-9_]*\})`)
	unclear = regexp.MustCompile("[$`][A-Za-z0-9_{(-]|`")
	// heredocStart takes the plain spellings: <<EOF, <<'EOF' and <<"EOF".
	heredocStart = regexp.MustCompile(`^<<\s?(['"]?)([A-Za-z_][A-Za-z0-9_]*)(['"]?)(?:[\s;|&)]|$)`)
)

func onlyText(command string) bool {
	parts, ok := shellCommands(sedLines.ReplaceAllString(command, "sed -n $1"))
	if !ok || len(parts) == 0 {
		return false
	}
	for _, p := range parts {
		if optionPrograms.MatchString(p) {
			// The option can be split by quotes, so look at the line without them.
			if plain := unquote.ReplaceAllString(command, ""); runsAnother.MatchString(plain) || unclear.MatchString(plain) {
				return false
			}
		}
		words := strings.Fields(p)
		if len(words) > 0 && words[0] == "find" && (strings.Contains(command, "$") || strings.ContainsAny(p, "*?[~")) {
			return false // the shell can turn these into -delete
		}
		for len(words) > 0 && shellAssignment.MatchString(words[0]) {
			// A variable can change what a program runs: GIT_EDITOR, PATH.
			return false
		}
		if len(words) == 0 {
			continue
		}
		if textPrograms[words[0]] || textShapes.MatchString(p) {
			continue
		}
		sub := textSubcommands[path.Base(words[0])]
		if sub == nil || words[0] != path.Base(words[0]) || len(words) < 2 || !sub.MatchString(words[1]) {
			return false
		}
	}
	return true
}

// shellCommands splits a command line into the simple commands in it, including
// the ones inside $( ), backticks and <( ). Quoted text stays out of the way. ok
// is false when something does not close, and for syntax where shells differ or
// that this does not follow, so a wrong guess is never taken for text.
func shellCommands(s string) (parts []string, ok bool) {
	var cur strings.Builder
	first := true // nothing of the current command was seen yet
	end := func() {
		first = true
		if t := strings.TrimSpace(cur.String()); t != "" {
			parts = append(parts, t)
		}
		cur.Reset()
	}
	// stack holds what is open: ' and " for quotes, ( for $( ) and ` for backticks.
	var stack []byte
	top := func() byte {
		if len(stack) == 0 {
			return 0
		}
		return stack[len(stack)-1]
	}
	pop := func() { stack = stack[:len(stack)-1] }
	next := func(i int) byte {
		if i+1 < len(s) {
			return s[i+1]
		}
		return 0
	}
	var heredocs []string // end markers, waiting for the end of the line
	redirect := -1        // where the last unquoted > was
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case top() == '\'':
			if c == '\'' {
				pop()
			}
		case c == '\\':
			if top() == '`' {
				return nil, false // \` opens another level
			}
			i++
			if top() != '"' && i < len(s) && s[i] != '\n' {
				cur.WriteString("\\") // an escaped name is not a name this knows
			}
		case c == '`':
			if top() != '`' && first {
				return nil, false // what it prints is the command
			}
			end()
			if top() == '`' {
				pop()
				first = false
			} else {
				stack = append(stack, '`')
			}
		case next(i) == '(' && (c == '$' || top() != '"' && (c == '<' || c == '>')):
			if next(i+1) == '(' {
				return nil, false // arithmetic, where << is not a heredoc
			}
			if first {
				return nil, false // what it prints is the command
			}
			end()
			stack = append(stack, '(')
			i++
		case top() == '"':
			if c == '"' {
				pop()
			}
		case c == '$' && (next(i) == '\'' || next(i) == '"'):
			return nil, false // $'\'' has its own rules for quotes
		case c == '#' && (i == 0 || strings.IndexByte(" \t\n;|&()", s[i-1]) >= 0):
			comment, _, _ := strings.Cut(s[i:], "\n")
			if strings.ContainsAny(comment, "'\"\\`$;|&<>(){}") {
				return nil, false // a comment can hold an odd quote, and some shells read on
			}
			for i+1 < len(s) && s[i+1] != '\n' {
				i++ // up to the newline, which ends the command as usual
			}
		case c == '\'' || c == '"':
			first = false
			stack = append(stack, c)
			cur.WriteByte('_') // keeps a quoted word a word
		case c == '<' && next(i) == '<':
			m := heredocStart.FindStringSubmatch(s[i:])
			if m == nil {
				return nil, false
			}
			heredocs = append(heredocs, m[1]+m[2]+m[3])
			i += strings.Index(m[0], m[2]) + len(m[2]) + len(m[3]) - 1
		case c == '\n':
			end()
			for _, marker := range heredocs {
				n, ok := heredocBody(s[i+1:], marker)
				if !ok {
					return nil, false
				}
				i += n
			}
			heredocs = nil
		case c == ')' && top() == '(':
			end()
			pop()
			first = false
		case c == '&' && redirect == i-1 && i > 0 && (next(i) == '-' || next(i) >= '0' && next(i) <= '9'): // 2>&1
		case strings.IndexByte(";|&(){}", c) >= 0:
			end()
		default:
			if c == '>' {
				redirect = i
			}
			first = first && (c == ' ' || c == '\t')
			cur.WriteByte(c)
		}
	}
	end()
	return parts, len(stack) == 0 && len(heredocs) == 0
}

// heredocBody returns the length of a heredoc body with its end line. marker is
// as written, so a quoted one is known to be plain text. An unquoted one is
// expanded by the shell, and is only accepted with nothing in it to expand.
func heredocBody(s, marker string) (n int, ok bool) {
	word := strings.Trim(marker, `'"`)
	for n < len(s) {
		line, _, more := strings.Cut(s[n:], "\n")
		if line == word {
			return n + len(line), true
		}
		if word == marker && strings.ContainsAny(line, "$`\\") {
			return 0, false
		}
		n += len(line)
		if !more {
			break
		}
		n++
	}
	return 0, false
}

// joinLines puts a command that is split with a backslash at the end of a line
// back on one line, the way the shell reads it. After a # the backslash may end
// a comment, which does not go on, so the words on both sides stay apart.
func joinLines(command string) string {
	pieces := strings.Split(command, "\\\n")
	if len(pieces) == 1 {
		return command
	}
	var b strings.Builder
	comment := false
	for i, piece := range pieces {
		if i > 0 && comment {
			b.WriteByte(' ')
		}
		b.WriteString(piece)
		// Only the last line of the piece goes on. A comment on an earlier line
		// ended with that line.
		lastLine := piece[strings.LastIndexByte(piece, '\n')+1:]
		startsLine := len(lastLine) < len(piece)
		comment = strings.Contains(lastLine, "#") || comment && !startsLine
	}
	return b.String()
}

// lineBreaks are the places in a command line where a failure does not stop what
// comes next. A command after && runs only when the ones before it worked. After
// ; or a new line it always runs, after || it runs because they failed, & does
// not wait for them, and | hides how they ended.
type lineBreaks struct {
	at     []int  // the ones the shell acts on
	quoted []int  // the ones in quotes, which count for a command that is in quotes too
	inside []bool // for each byte, whether it is in quotes
}

// findLineBreaks follows no more shell syntax than it needs. Where it cannot be
// sure what is quoted, all of them count.
func findLineBreaks(s string) lineBreaks {
	b := lineBreaks{inside: make([]bool, len(s))}
	var quote byte
	escaped := false // the byte before this one was a backslash that counts
	for i := 0; i < len(s); i++ {
		c := s[i]
		b.inside[i] = quote != 0
		switch {
		case escaped:
			escaped = false
		case c == '\\' && quote != '\'':
			escaped = true
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		case strings.HasPrefix(s[i:], "&&"):
			i++ // now on the second &, and a line break after it does not end the command
			for i+1 < len(s) && strings.IndexByte(" \t\r\n", s[i+1]) >= 0 {
				i++
			}
		case c == '&' && (i > 0 && (s[i-1] == '>' || s[i-1] == '<') || strings.HasPrefix(s[i:], "&>")): // 2>&1 and &>file
		case strings.IndexByte(";|&\n", c) >= 0 && quote != 0:
			b.quoted = append(b.quoted, i)
		case strings.IndexByte(";|&\n", c) >= 0:
			b.at = append(b.at, i)
		}
	}
	if quote != 0 || strings.ContainsAny(s, "#`") || strings.Contains(s, "$'") || strings.Contains(s, "$(") {
		b.at = append(b.at, b.quoted...)
	}
	return b
}

// between is true when the command that matched at "to" runs even if the one
// that matched at "from" failed.
func (b lineBreaks) between(s string, from, to int) bool {
	// A match can start with the mark in front of its command.
	for ; from < to && strings.IndexByte(" \t\n;|&(){}", s[from]) >= 0; from++ {
	}
	for ; to < len(s) && strings.IndexByte(" \t\n;|&(){}", s[to]) >= 0; to++ {
	}
	in := func(at int) bool { return from <= at && at < to }
	return slices.ContainsFunc(b.at, in) || from < len(s) && b.inside[from] && slices.ContainsFunc(b.quoted, in)
}
